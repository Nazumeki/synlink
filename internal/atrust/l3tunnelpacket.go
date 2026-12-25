package atrust

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"gvisor.dev/gvisor/pkg/tcpip/header"

	"synlink/internal/route"
)

func (t *l3Tunnel) processIPv4(packet []byte) error {
	meta, err := buildPacketMeta(packet)
	if err != nil {
		return err
	}
	protocol := protoName(meta.proto)
	resource, ok := t.resourceIndex.MatchPacket(meta.dstIP, protocol, int(meta.dstPort))
	if !ok {
		return fmt.Errorf("%s:%d [%s]: %w", meta.dstIP, meta.dstPort, protocol, route.ErrResourceNotFound)
	}
	return t.writePacket(meta, packet, resource.AppID, resource.NodeGroupID)
}

func (t *l3Tunnel) writePacket(meta packetMeta, packet []byte, appID, nodeGroupID string) error {
	meta.key = connTrackKey(meta)

	// A closed cached connection can be replaced once without holding up other flows.
	for range 2 {
		conn, err := t.getConn(nodeGroupID)
		if isClosedConnErr(err) {
			return nil
		}
		if err != nil {
			return err
		}
		err = conn.WritePacket(meta, appID, nodeGroupID, packet)
		if isAuthTimeoutErr(err) {
			return nil
		}
		if !isClosedConnErr(err) {
			return err
		}
		t.evictConn(nodeGroupID, conn)
		t.startReconnect(nodeGroupID)
	}
	return nil
}

func isClosedConnErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	return strings.Contains(err.Error(), "use of closed network connection")
}

func isAuthTimeoutErr(err error) bool {
	return errors.Is(err, errL3TunnelAuthTimeout)
}

func validTCP(p header.TCP) bool {
	return len(p) >= header.TCPMinimumSize && p.DataOffset() >= header.TCPMinimumSize && int(p.DataOffset()) <= len(p)
}

func buildPacketMeta(packet header.IPv4) (packetMeta, error) {
	if !packet.IsValid(len(packet)) {
		return packetMeta{}, errors.New("invalid IPv4 header")
	}
	meta := packetMeta{atype: 4, proto: int(packet.Protocol()), srcIP: packet.SourceAddressSlice(), dstIP: packet.DestinationAddressSlice()}
	switch packet.TransportProtocol() {
	case header.TCPProtocolNumber:
		tcp := header.TCP(packet.Payload())
		if !validTCP(tcp) {
			return packetMeta{}, errors.New("invalid TCP header")
		}
		meta.srcPort, meta.dstPort = tcp.SourcePort(), tcp.DestinationPort()
	case header.UDPProtocolNumber:
		udp := header.UDP(packet.Payload())
		if len(udp) < header.UDPMinimumSize {
			return packetMeta{}, errors.New("truncated UDP header")
		}
		meta.srcPort, meta.dstPort = udp.SourcePort(), udp.DestinationPort()
	case header.ICMPv4ProtocolNumber:
	default:
		return packetMeta{}, fmt.Errorf("protocol %d: %w", packet.Protocol(), route.ErrResourceNotFound)
	}
	return meta, nil
}
