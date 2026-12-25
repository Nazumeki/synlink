package gvisor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"

	"synlink/internal/route"
)

type Stack struct {
	gvisorStack *stack.Stack

	endpoint *endpoint
	ipMu     sync.Mutex
	ip       tcpip.Address
}

const nicID tcpip.NICID = 1
const mtu uint32 = 1400
const maxInboundPacketSize = 65535

type endpoint struct {
	l3Conn io.ReadWriteCloser
	failed chan error

	dispatcher stack.NetworkDispatcher
}

func (ep *endpoint) ParseHeader(*stack.PacketBuffer) bool {
	return true
}

func (ep *endpoint) MTU() uint32 {
	return mtu
}

func (ep *endpoint) SetMTU(uint32) {}

func (ep *endpoint) MaxHeaderLength() uint16 {
	return 0
}

func (ep *endpoint) LinkAddress() tcpip.LinkAddress {
	return ""
}

func (ep *endpoint) SetLinkAddress(addr tcpip.LinkAddress) {}

func (ep *endpoint) Capabilities() stack.LinkEndpointCapabilities {
	return stack.CapabilityNone
}

func (ep *endpoint) Attach(dispatcher stack.NetworkDispatcher) {
	ep.dispatcher = dispatcher
}

func (ep *endpoint) IsAttached() bool {
	return ep.dispatcher != nil
}

func (ep *endpoint) Wait() {}

func (ep *endpoint) ARPHardwareType() header.ARPHardwareType {
	return header.ARPHardwareNone
}

func (ep *endpoint) AddHeader(*stack.PacketBuffer) {}

func (ep *endpoint) Close() {}

func (ep *endpoint) SetOnCloseAction(func()) {}

// WritePackets forwards each datagram in one write to preserve packet boundaries.
func (ep *endpoint) WritePackets(list stack.PacketBufferList) (int, tcpip.Error) {
	for _, packetBuffer := range list.AsSlice() {
		buf := bytes.Join(packetBuffer.AsSlices(), nil)

		if _, err := ep.l3Conn.Write(buf); err != nil && !errors.Is(err, route.ErrResourceNotFound) {
			ep.fail(err)
			return 0, &tcpip.ErrAborted{}
		}
	}
	return list.Len(), nil
}

// New takes ownership of the packet connection.
func New(ip net.IP, conn io.ReadWriteCloser) (*Stack, error) {
	if ip.To4() == nil {
		conn.Close()
		return nil, errors.New("no VPN IPv4 address")
	}
	s := &Stack{}

	s.gvisorStack = stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
		HandleLocal:        true,
	})

	s.endpoint = &endpoint{
		l3Conn: conn, failed: make(chan error, 1),
	}

	tcpipErr := s.gvisorStack.CreateNIC(nicID, s.endpoint)
	if tcpipErr != nil {
		s.Close()
		return nil, errors.New(tcpipErr.String())
	}

	if err := s.UpdateIP(ip); err != nil {
		s.Close()
		return nil, err
	}

	sOpt := tcpip.TCPSACKEnabled(true)
	s.gvisorStack.SetTransportProtocolOption(tcp.ProtocolNumber, &sOpt)
	cOpt := tcpip.CongestionControlOption("cubic")
	s.gvisorStack.SetTransportProtocolOption(tcp.ProtocolNumber, &cOpt)
	s.gvisorStack.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, NIC: nicID})

	return s, nil
}

func (s *Stack) UpdateIP(ip net.IP) error {
	ip = ip.To4()
	if ip == nil {
		return errors.New("virtual IP update is not IPv4")
	}
	newAddr := tcpip.AddrFromSlice(ip)
	s.ipMu.Lock()
	defer s.ipMu.Unlock()
	if newAddr == s.ip {
		return nil
	}
	protoAddr := tcpip.ProtocolAddress{
		AddressWithPrefix: tcpip.AddressWithPrefix{Address: newAddr, PrefixLen: 32},
		Protocol:          ipv4.ProtocolNumber,
	}
	if err := s.gvisorStack.AddProtocolAddress(nicID, protoAddr, stack.AddressProperties{}); err != nil {
		return errors.New(err.String())
	}
	if s.ip.Len() != 0 {
		if err := s.gvisorStack.RemoveAddress(nicID, s.ip); err != nil {
			_ = s.gvisorStack.RemoveAddress(nicID, newAddr)
			return errors.New(err.String())
		}
	}
	s.ip = newAddr
	return nil
}

func (s *Stack) Close() {
	_ = s.endpoint.l3Conn.Close()
	s.gvisorStack.Close()
}

func (ep *endpoint) fail(err error) {
	select {
	case ep.failed <- err:
	default:
	}
}

func (s *Stack) Failed() <-chan error { return s.endpoint.failed }

func (s *Stack) Run() {
	buf := make([]byte, maxInboundPacketSize)
	for {
		n, err := s.endpoint.l3Conn.Read(buf)
		if err != nil {
			s.endpoint.fail(err)
			return
		}
		if n == 0 {
			continue
		}
		packet := makeInboundPacketBuffer(buf, n)
		s.endpoint.dispatcher.DeliverNetworkPacket(header.IPv4ProtocolNumber, packet)
		packet.DecRef()
	}
}

func makeInboundPacketBuffer(buf []byte, n int) *stack.PacketBuffer {
	return stack.NewPacketBuffer(stack.PacketBufferOptions{
		Payload: buffer.MakeWithData(buf[:n]),
	})
}

func (s *Stack) DialTCP(ctx context.Context, addr *net.TCPAddr) (net.Conn, error) {
	return gonet.DialContextTCP(ctx, s.gvisorStack, tcpip.FullAddress{
		NIC:  nicID,
		Port: uint16(addr.Port),
		Addr: tcpip.AddrFromSlice(addr.IP.To4()),
	}, header.IPv4ProtocolNumber)
}

func (s *Stack) DialUDP(ctx context.Context, addr *net.UDPAddr) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return gonet.DialUDP(s.gvisorStack, nil, &tcpip.FullAddress{
		NIC:  nicID,
		Port: uint16(addr.Port),
		Addr: tcpip.AddrFromSlice(addr.IP.To4()),
	}, header.IPv4ProtocolNumber)
}
