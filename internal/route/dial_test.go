package route

import (
	"context"
	"errors"
	"net"
	"testing"
)

type recordingStack struct{ used string }

func (s *recordingStack) DialTCP(context.Context, *net.TCPAddr) (net.Conn, error) {
	s.used = "packet TCP"
	return nil, net.ErrClosed
}
func (s *recordingStack) DialUDP(context.Context, *net.UDPAddr) (net.Conn, error) {
	s.used = "packet UDP"
	return nil, net.ErrClosed
}

func TestDialRoutes(t *testing.T) {
	ip := net.ParseIP("192.0.2.5")
	stack := new(recordingStack)
	config := Config{
		IPs: NewIPIndex([]Resource{
			{IPMin: ip, IPMax: ip, PortMin: 1, PortMax: 65535, Protocol: "all", EnableTCPPrefL3: true},
			{IPMin: ip, IPMax: ip, PortMin: 443, PortMax: 443, Protocol: "tcp", AppID: "ip"},
		}),
		Hosts: map[string][]net.IP{"a.example.com": {ip}, "example.com": {ip}, "notexample.com": {ip}},
		Domains: Domains{
			"*.Example.COM.": {{Protocol: "tcp", PortMin: 80, PortMax: 443, AppID: "wildcard"}},
			"a.example.com":  {{PortMin: 1, PortMax: 65535, Protocol: "tcp", EnableTCPPrefL3: true}, {PortMin: 443, PortMax: 443, Protocol: "tcp", AppID: "web"}},
		},
		Tunnel: func(ctx context.Context, addr *net.TCPAddr, domain string, r Resource) (net.Conn, error) {
			if !addr.IP.Equal(ip) {
				t.Errorf("wrong IP %s", addr.IP)
			}
			stack.used = r.AppID + "/" + domain
			return nil, net.ErrClosed
		},
	}
	d := New(stack, config)
	defer d.Close()
	for _, tc := range []struct{ network, addr, want string }{
		{"tcp", "A.example.com.:443", "web/a.example.com"},
		{"tcp", "a.example.com:80", "wildcard/a.example.com"},
		{"tcp", "a.example.com:8080", "packet TCP"},
		{"tcp", "example.com:443", "ip/"},
		{"tcp", "notexample.com:443", "ip/"},
		{"tcp", "192.0.2.5:443", "ip/"},
		{"tcp", "192.0.2.5:80", "packet TCP"},
		{"udp", "a.example.com:443", "packet UDP"},
	} {
		stack.used = ""
		if _, err := d.Dial(t.Context(), tc.network, tc.addr); !errors.Is(err, net.ErrClosed) || stack.used != tc.want {
			t.Errorf("%s %s used %q, want %q (err %v)", tc.network, tc.addr, stack.used, tc.want, err)
		}
	}
}

func TestBareDomainAndProtocolBoundaries(t *testing.T) {
	domains := Domains{"example.com": {{Protocol: "all", PortMin: 80, PortMax: 80}, {Protocol: "icmp"}}}
	for _, host := range []string{"example.com", "a.example.com", "notexample.com"} {
		for _, tc := range []struct {
			network string
			port    int
			allowed bool
		}{{"tcp", 80, true}, {"udp", 80, true}, {"icmp", -1, true}, {"tcp", 443, false}} {
			if _, ok := domains.Match(host, tc.network, tc.port); ok != (tc.allowed && host != "notexample.com") {
				t.Errorf("%s %v matched %t", host, tc, ok)
			}
		}
	}
}

func TestUnmatchedDestinationDialsDirectly(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := New(nil, Config{})
	defer d.Close()
	c, err := d.Dial(t.Context(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
