package gvisor

import (
	"bytes"
	"net"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/header"

	"synlink/internal/route"
)

func TestInboundPacketBufferPreservesReadBytes(t *testing.T) {
	buf := []byte{0x45, 0x00, 0x12, 0x34, 0x00, 0x00}
	const bytesRead = 4
	packet := makeInboundPacketBuffer(buf, bytesRead)
	defer packet.DecRef()
	got := bytes.Join(packet.AsSlices(), nil)
	if !bytes.Equal(got[:bytesRead], buf[:bytesRead]) {
		t.Fatalf("packet prefix = % X, want % X", got[:bytesRead], buf[:bytesRead])
	}
}

func TestInboundPacketBufferExcludesUnreadCapacity(t *testing.T) {
	buf := []byte{0x45, 0x00, 0x12, 0x34, 0xde, 0xad}
	const bytesRead = 4
	packet := makeInboundPacketBuffer(buf, bytesRead)
	defer packet.DecRef()

	got := bytes.Join(packet.AsSlices(), nil)
	if !bytes.Equal(got, buf[:bytesRead]) {
		t.Fatalf("packet = % X, want only read bytes % X", got, buf[:bytesRead])
	}
}

func TestStackUpdatesAddressAndReportsTunnelFailure(t *testing.T) {
	conn, peer := net.Pipe()
	defer peer.Close()
	stack, err := New(net.IPv4(10, 0, 0, 1), conn)
	if err != nil {
		t.Fatal(err)
	}
	defer stack.Close()
	next := net.IPv4(10, 0, 0, 2)
	if err := stack.UpdateIP(next); err != nil {
		t.Fatal(err)
	}
	if err := stack.UpdateIP(net.IPv6loopback); err == nil || !net.IP(stack.ip.AsSlice()).Equal(next) {
		t.Fatal("invalid update changed stack address")
	}
	go stack.Run()
	peer.Close()
	select {
	case err := <-stack.Failed():
		if err == nil {
			t.Fatal("missing failure")
		}
	case <-time.After(time.Second):
		t.Fatal("tunnel failure did not reach caller")
	}
}

// Exercise the full outbound and inbound packet paths without a campus gateway.
func TestRoutedUDPRoundTrip(t *testing.T) {
	local := net.IPv4(192, 0, 2, 10)
	remote := net.IPv4(198, 51, 100, 5)
	endpoint, peer := net.Pipe()
	defer peer.Close()
	deadline := time.Now().Add(3 * time.Second)
	peer.SetDeadline(deadline)
	endpoint.SetDeadline(deadline)
	stack, err := New(local, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer stack.Close()
	go stack.Run()
	dialer := route.New(stack, route.Config{
		Hosts: map[string][]net.IP{"campus.invalid": {remote}},
		IPs:   route.NewIPIndex([]route.Resource{{IPMin: remote, IPMax: remote, Protocol: "udp", PortMin: 53, PortMax: 53}}),
	})
	defer dialer.Close()
	conn, err := dialer.Dial(t.Context(), "udp", "campus.invalid:53")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(deadline)
	sent := make(chan error, 1)
	go func() { _, err := conn.Write([]byte("query")); sent <- err }()
	buf := make([]byte, 1500)
	n, err := peer.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	packet := header.IPv4(buf[:n])
	if !packet.IsValid(n) || packet.TransportProtocol() != header.UDPProtocolNumber ||
		!local.Equal(packet.SourceAddressSlice()) || !remote.Equal(packet.DestinationAddressSlice()) {
		t.Fatalf("unexpected outbound packet %x", buf[:n])
	}
	udp := header.UDP(packet.Payload())
	if udp.DestinationPort() != 53 || string(udp.Payload()) != "query" {
		t.Fatal("wrong UDP destination or payload")
	}
	// Reversing the addresses and ports preserves both checksums.
	src, dst := packet.SourceAddress(), packet.DestinationAddress()
	packet.SetSourceAddress(dst)
	packet.SetDestinationAddress(src)
	port := udp.SourcePort()
	udp.SetSourcePort(53)
	udp.SetDestinationPort(port)
	if _, err := peer.Write(packet); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 64)
	n, err = conn.Read(reply)
	if err != nil || string(reply[:n]) != "query" {
		t.Fatalf("reply %q, err %v", reply[:n], err)
	}
}
