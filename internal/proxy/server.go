package proxy

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/shadowsocks/go-shadowsocks2/core"
	"github.com/skip2/go-qrcode"
	"github.com/things-go/go-socks5"
	"github.com/things-go/go-socks5/statute"
	"golang.org/x/term"
)

const mobileCipher = "aes-256-gcm"

type Server struct {
	socks, http, mobile net.Listener
	udp                 net.PacketConn
	key                 string
	cipher              core.Cipher
}

func Listen(mobile netip.Addr) (*Server, error) {
	s := new(Server)
	var err error
	s.socks, err = net.Listen("tcp4", "127.0.0.1:11080")
	if err != nil {
		return nil, err
	}
	s.http, err = net.Listen("tcp4", "127.0.0.1:18888")
	if err != nil {
		s.Close()
		return nil, err
	}
	if mobile.IsValid() {
		if err = s.listenMobile(netip.AddrPortFrom(mobile, 18388)); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Server) listenMobile(addr netip.AddrPort) error {
	key := make([]byte, 32)
	rand.Read(key)
	s.key = hex.EncodeToString(key)
	var err error
	s.cipher, err = core.PickCipher(mobileCipher, nil, s.key)
	if err != nil {
		return err
	}
	s.mobile, err = net.Listen("tcp4", addr.String())
	if err != nil {
		return err
	}
	s.udp, err = net.ListenPacket("udp4", s.mobile.Addr().String())
	return err
}

type Endpoints struct {
	SOCKS5   string `json:"socks5"`
	HTTP     string `json:"http"`
	Mobile   string `json:"mobile,omitempty"`
	Link     string `json:"link,omitempty"`
	password string
}

func (s *Server) Endpoints() Endpoints {
	e := Endpoints{SOCKS5: s.socks.Addr().String(), HTTP: s.http.Addr().String()}
	if s.mobile == nil {
		return e
	}
	// SIP002 encodes the method and password together as URL-safe userinfo.
	credentials := base64.RawURLEncoding.EncodeToString([]byte(mobileCipher + ":" + s.key))
	e.Mobile, e.password = s.mobile.Addr().String(), s.key
	e.Link = "ss://" + credentials + "@" + e.Mobile + "#Synlink"
	return e
}

func (e Endpoints) Print(output io.Writer) {
	fmt.Fprintf(output, "SOCKS5 %s\nHTTP %s\n", e.SOCKS5, e.HTTP)
	if e.Link == "" {
		return
	}
	fmt.Fprintf(output, "Shadowsocks %s  %s  session password %s\nPrivate import link %s\n", e.Mobile, mobileCipher, e.password, e.Link)
	if f, ok := output.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if qr, err := qrcode.New(e.Link, qrcode.Medium); err == nil {
			fmt.Fprint(output, qr.ToSmallString(false))
		}
	}
}

func (s *Server) Close() {
	for _, listener := range []net.Listener{s.socks, s.http, s.mobile} {
		if listener != nil {
			listener.Close()
		}
	}
	if s.udp != nil {
		s.udp.Close()
	}
}

type DialFunc func(context.Context, string, string) (net.Conn, error)

// Preserve the requested hostname until the shared dialer applies VPN DNS and domain rules.
type keepHostname struct{}

func (keepHostname) Resolve(ctx context.Context, _ string) (context.Context, net.IP, error) {
	return ctx, nil, nil
}

// UDP ASSOCIATE names the local sender. The relay checks its IP and port
// before passing each datagram's destination to the VPN dialer.
func resolveUDPSender(ctx context.Context, w io.Writer, req *socks5.Request) error {
	addr := req.DestAddr
	if addr.AddrType != statute.ATYPDomain {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", addr.FQDN)
	if err != nil || len(ips) == 0 || ips[0].IsUnspecified() {
		if err := socks5.SendReply(w, statute.RepHostUnreachable, nil); err != nil {
			return err
		}
		return fmt.Errorf("cannot resolve SOCKS5 UDP sender %q", addr.FQDN)
	}
	addr.IP = ips[0]
	return nil
}

func (s *Server) Serve(ctx context.Context, dial DialFunc) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 4)
	socksServer := socks5.NewServer(
		socks5.WithResolver(keepHostname{}),
		socks5.WithAssociateMiddleware(resolveUDPSender),
		socks5.WithDial(func(_ context.Context, network, addr string) (net.Conn, error) {
			return dial(ctx, network, addr)
		}),
	)
	transport := &http.Transport{DialContext: dial, MaxIdleConnsPerHost: 10, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 30 * time.Second}
	defer transport.CloseIdleConnections()
	web := &http.Server{Handler: httpHandler(ctx, transport), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	defer web.Close()
	go func() {
		errs <- servePeers(ctx, s.socks, func(conn net.Conn) { _ = socksServer.ServeConn(conn) })
	}()
	go func() { errs <- web.Serve(s.http) }()
	if s.mobile != nil {
		go func() {
			errs <- servePeers(ctx, s.mobile, func(conn net.Conn) { s.mobileTCP(ctx, conn, dial) })
		}()
		go func() { errs <- serveUDP(ctx, s.cipher.PacketConn(s.udp), dial) }()
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-errs:
		return err
	}
}

// A GUI process outlives the tunnel. Close every client, including clients
// still negotiating a handshake, when the user disconnects.
func servePeers(ctx context.Context, listener net.Listener, serve func(net.Conn)) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go func() {
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			serve(conn)
		}()
	}
}
