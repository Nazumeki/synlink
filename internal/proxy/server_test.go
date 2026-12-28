package proxy

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/shadowsocks/go-shadowsocks2/core"
	"github.com/shadowsocks/go-shadowsocks2/socks"
	"github.com/things-go/go-socks5/statute"
)

func listener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func datagram(t *testing.T) net.PacketConn {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

func start(t *testing.T, s *Server) {
	t.Helper()
	startWithDial(t, s, (&net.Dialer{}).DialContext)
}

func startWithDial(t *testing.T, s *Server, dial DialFunc) {
	t.Helper()
	t.Cleanup(s.Close)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, dial) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("shutdown timed out")
		}
	})
}

func TestSOCKSUDPAssociation(t *testing.T) {
	s := &Server{socks: listener(t), http: listener(t)}
	origin := datagram(t)
	startWithDial(t, s, func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "udp" || addr != "campus.invalid:53" {
			return nil, fmt.Errorf("unexpected destination %s %s", network, addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, origin.LocalAddr().String())
	})
	for _, tc := range []struct {
		name   string
		sender statute.AddrSpec
		want   byte
	}{
		{"IPv4", statute.AddrSpec{AddrType: statute.ATYPIPv4, IP: net.IPv4(127, 0, 0, 1)}, statute.RepSuccess},
		{"hostname", statute.AddrSpec{AddrType: statute.ATYPDomain, FQDN: "localhost"}, statute.RepSuccess},
		{"unspecified", statute.AddrSpec{AddrType: statute.ATYPIPv4, IP: net.IPv4zero}, statute.RepSuccess},
		{"empty hostname", statute.AddrSpec{AddrType: statute.ATYPDomain}, statute.RepHostUnreachable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := datagram(t)
			control, err := net.DialTimeout("tcp", s.socks.Addr().String(), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer control.Close()
			deadline := time.Now().Add(3 * time.Second)
			control.SetDeadline(deadline)
			client.SetDeadline(deadline)
			origin.SetDeadline(deadline)
			if _, err := control.Write([]byte{5, 1, 0}); err != nil {
				t.Fatal(err)
			}
			if reply, err := statute.ParseMethodReply(control); err != nil || reply.Method != 0 {
				t.Fatalf("SOCKS negotiation %+v, %v", reply, err)
			}
			req := statute.Request{Version: statute.VersionSocks5, Command: statute.CommandAssociate, DstAddr: tc.sender}
			req.DstAddr.Port = client.LocalAddr().(*net.UDPAddr).Port
			if _, err := control.Write(req.Bytes()); err != nil {
				t.Fatal(err)
			}
			reply, err := statute.ParseReply(control)
			if err != nil || reply.Response != tc.want {
				t.Fatalf("UDP association %+v, %v, want status %d", reply, err, tc.want)
			}
			if tc.want != statute.RepSuccess {
				return
			}
			relay := &net.UDPAddr{IP: reply.BndAddr.IP, Port: reply.BndAddr.Port}
			packet, err := statute.NewDatagram("campus.invalid:53", []byte("query"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.WriteTo(packet.Bytes(), relay); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 512)
			n, peer, err := origin.ReadFrom(buf)
			if err != nil || string(buf[:n]) != "query" {
				t.Fatalf("origin received %q, %v", buf[:n], err)
			}
			if _, err := origin.WriteTo([]byte("answer"), peer); err != nil {
				t.Fatal(err)
			}
			n, _, err = client.ReadFrom(buf)
			if err != nil {
				t.Fatal(err)
			}
			got, err := statute.ParseDatagram(buf[:n])
			if err != nil || got.DstAddr.String() != "campus.invalid:53" || string(got.Data) != "answer" {
				t.Fatalf("client received %+v, %v", got, err)
			}
		})
	}
}

func TestProxyRequests(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Error("proxy credentials forwarded")
		}
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusFound)
		fmt.Fprint(w, "campus")
	})
	plain := httptest.NewServer(handler)
	defer plain.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()
	s := &Server{socks: listener(t), http: listener(t)}
	start(t, s)
	for _, tc := range []struct {
		scheme string
		l      net.Listener
		origin *httptest.Server
	}{
		{"http", s.http, plain}, {"http", s.http, secure}, {"socks5", s.socks, plain},
	} {
		transport := tc.origin.Client().Transport.(*http.Transport).Clone()
		transport.Proxy = http.ProxyURL(&url.URL{Scheme: tc.scheme, Host: tc.l.Addr().String()})
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequest("GET", tc.origin.URL, nil)
		if tc.scheme == "http" && tc.origin == plain {
			req.Header.Set("Proxy-Authorization", "private")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 302 || string(data) != "campus" || resp.Header.Get("Location") != "/elsewhere" {
			t.Fatalf("%s: %d %q %v", tc.scheme, resp.StatusCode, data, err)
		}
	}
}

func TestDisconnectClosesNegotiatingProxyClients(t *testing.T) {
	s := &Server{socks: listener(t), http: listener(t)}
	defer s.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, (&net.Dialer{}).DialContext) }()
	conn, err := net.DialTimeout("tcp", s.socks.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil || reply != [2]byte{5, 0} {
		t.Fatalf("SOCKS5 greeting %v: %v", reply, err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(reply[:]); err != io.EOF {
		t.Fatalf("expected the sign-in socket to close, got %v", err)
	}
}

// go-shadowsocks2 shares a replay filter across the process. Run the
// test client separately so its own outgoing packets aren't rejected.
func TestMobileTraffic(t *testing.T) {
	if cfg := os.Getenv("SYNLINK_TEST_PEERS"); cfg != "" {
		peers := strings.Fields(cfg)
		link, err := url.Parse(peers[0])
		if err != nil || link.Scheme != "ss" || link.User == nil || link.Fragment != "Synlink" {
			t.Fatal("invalid Shadowsocks link")
		}
		credentials, err := base64.RawURLEncoding.DecodeString(link.User.Username())
		method, password, ok := strings.Cut(string(credentials), ":")
		if err != nil || !ok || method != "aes-256-gcm" || password == "" {
			t.Fatal("invalid Shadowsocks credentials")
		}
		cipher, err := core.PickCipher(method, nil, password)
		if err != nil {
			t.Fatal(err)
		}
		tcp, err := net.DialTimeout("tcp", link.Host, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer tcp.Close()
		tcp.SetDeadline(time.Now().Add(5 * time.Second))
		sc := cipher.StreamConn(tcp)
		if _, err = sc.Write(socks.ParseAddr(peers[1])); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(sc, "GET / HTTP/1.1\r\nHost: test\r\nConnection: close\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(sc), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != "mobile" {
			t.Fatalf("mobile TCP: %q, %v", body, err)
		}
		udp := cipher.PacketConn(datagram(t))
		addr, err := net.ResolveUDPAddr("udp", link.Host)
		if err != nil {
			t.Fatal(err)
		}
		udp.SetDeadline(time.Now().Add(5 * time.Second))
		for i, target := range peers[2:] {
			if _, err := udp.WriteTo(append(socks.ParseAddr(target), '?'), addr); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 512)
			n, _, err := udp.ReadFrom(buf)
			if err != nil {
				t.Fatal(err)
			}
			header := socks.SplitAddr(buf[:n])
			if header == nil || header.String() != target || string(buf[len(header):n]) != fmt.Sprint(i) {
				t.Fatal("UDP response for wrong destination")
			}
		}
		return
	}
	s := &Server{socks: listener(t), http: listener(t)}
	var out strings.Builder
	s.Endpoints().Print(&out)
	if strings.Contains(out.String(), "ss://") || strings.Contains(out.String(), "password") {
		t.Fatal("unexpected mobile credentials without --mobile")
	}
	in := listenTCPWithFreeUDPPort(t)
	addr := in.Addr().(*net.TCPAddr).AddrPort()
	in.Close()
	if err := s.listenMobile(addr); err != nil {
		s.Close()
		t.Fatal(err)
	}
	start(t, s)
	out.Reset()
	s.Endpoints().Print(&out)
	_, link, ok := strings.Cut(out.String(), "ss://")
	if !ok || strings.ContainsAny(link, "█▀▄") {
		t.Fatal("expected a text import link without a QR code in redirected output")
	}
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "mobile") }))
	defer origin.Close()
	peers := []string{"ss://" + strings.TrimSpace(link), origin.Listener.Addr().String()}
	for i := range 2 {
		pc := datagram(t)
		peers = append(peers, pc.LocalAddr().String())
		go func() {
			if _, from, err := pc.ReadFrom(make([]byte, 10)); err == nil {
				pc.WriteTo([]byte(fmt.Sprint(i)), from)
			}
		}()
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMobileTraffic$")
	cmd.Env = append(os.Environ(), "SYNLINK_TEST_PEERS="+strings.Join(peers, " "))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mobile client: %v\n%s", err, output)
	}
}

func TestProxyPreservesHostnameForVPNRouting(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer origin.Close()
	s := &Server{socks: listener(t), http: listener(t)}
	startWithDial(t, s, func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != "campus.invalid:80" {
			return nil, fmt.Errorf("unexpected destination %s %s", network, address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, origin.Listener.Addr().String())
	})
	for scheme, l := range map[string]net.Listener{"socks5": s.socks, "http": s.http} {
		tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: scheme, Host: l.Addr().String()})}
		defer tr.CloseIdleConnections()
		res, err := (&http.Client{Transport: tr, Timeout: 3 * time.Second}).Get("http://campus.invalid/")
		if err != nil {
			t.Fatal(scheme, err)
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			t.Fatalf("%s response: %s", scheme, res.Status)
		}
	}
}
