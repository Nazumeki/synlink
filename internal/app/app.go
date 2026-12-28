// Package app runs the same VPN tunnel and local proxy listeners for both frontends.
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"

	"synlink/internal/atrust/auth"
	"synlink/internal/gvisor"
	"synlink/internal/login"
	"synlink/internal/proxy"
	"synlink/internal/route"
)

type Config struct {
	Protocol string
	Host     string
	Port     int
	Mobile   netip.Addr
}

var hostname = regexp.MustCompile(`(?i)^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

var (
	ErrProxyListen  = errors.New("cannot open proxy listeners")
	ErrDisconnected = errors.New("VPN tunnel disconnected")
)

func ValidHost(host string) bool {
	return len(host) <= 253 && hostname.MatchString(host)
}

func (c Config) Validate() error {
	if !ValidHost(c.Host) {
		return errors.New("enter a gateway hostname without a URL scheme or port")
	}
	if c.Protocol != "easyconnect" && c.Protocol != "atrust" {
		return errors.New("unsupported gateway protocol")
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("invalid gateway port")
	}
	if c.Mobile.IsValid() && (!c.Mobile.Is4() || !c.Mobile.IsPrivate()) {
		return errors.New("use a private LAN IPv4 address")
	}
	return nil
}

type Ready struct {
	Endpoints proxy.Endpoints
	Session   *auth.SavedSession
}

// Run blocks until cancellation or tunnel failure. All resources belong to this run.
func Run(ctx context.Context, config Config, ask login.Prompt, ready func(Ready)) error {
	if err := config.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	listeners, err := proxy.Listen(config.Mobile)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrProxyListen, err)
	}
	defer listeners.Close()
	vpn, saved, err := login.Connect(ctx, config.Protocol, config.Host, config.Port, ask)
	if err != nil {
		return err
	}
	defer vpn.Close()
	ip, err := vpn.IP()
	if err != nil {
		return login.GatewayError("read VPN address", err)
	}
	conn, err := vpn.NewL3Conn()
	if err != nil {
		return login.GatewayError("open VPN tunnel", err)
	}
	stack, err := gvisor.New(ip, conn)
	if err != nil {
		return login.GatewayError("open VPN tunnel", err)
	}
	defer stack.Close()
	if updater, ok := vpn.(interface{ SetIPUpdateHandler(func(net.IP) error) }); ok {
		updater.SetIPUpdateHandler(stack.UpdateIP)
	}
	dialer := route.New(stack, vpn.Routes())
	defer dialer.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	ready(Ready{Endpoints: listeners.Endpoints(), Session: saved})
	go stack.Run()
	done := make(chan error, 1)
	go func() { done <- listeners.Serve(ctx, dialer.Dial) }()
	select {
	case err := <-done:
		return err
	case <-stack.Failed():
		cancel()
		<-done
		return ErrDisconnected
	}
}
