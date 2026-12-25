package atrust

import (
	"fmt"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip/header"
)

func TestIsAuthTimeoutErr(t *testing.T) {
	err := fmt.Errorf("%w for 4:<client-ip>:<client-port>-<dns-server>:53", errL3TunnelAuthTimeout)
	if !isAuthTimeoutErr(err) {
		t.Fatal("expected wrapped l3 tunnel auth timeout to be recognized")
	}

	if isAuthTimeoutErr(nil) {
		t.Fatal("nil error must not be treated as auth timeout")
	}

	if isAuthTimeoutErr(fmt.Errorf("l3-tunnel auth timeout for unrelated text")) {
		t.Fatal("plain text error must not be treated as auth timeout")
	}
}

func TestRejectTruncatedHeaders(t *testing.T) {
	for _, packet := range []header.IPv4{makeUDPPacket(1, 2), makeTCPPacket(header.TCPFlagSyn)} {
		for n := 0; n < len(packet); n++ {
			packet.SetTotalLength(uint16(n))
			if _, err := buildPacketMeta(packet[:n]); err == nil {
				t.Fatalf("accepted %d byte packet", n)
			}
		}
	}
}
