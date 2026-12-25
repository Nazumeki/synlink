package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"

	"synlink/clients"
	"synlink/internal/gvisor"
	"synlink/internal/proxy"
	"synlink/internal/route"
)

type options struct {
	protocol, host string
	port           int
	mobile         netip.Addr
}

func (o options) address() string { return net.JoinHostPort(o.host, strconv.Itoa(o.port)) }

var hostname = regexp.MustCompile(`(?i)^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

func parse(args []string, out io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("synlink", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	usage := func() {
		fmt.Fprintln(out, "Usage: synlink <easyconnect|atrust> --server HOST [--port PORT] [--mobile LAN_IP]")
		fmt.Fprintln(out, "       synlink profiles --server HOST")
	}
	if len(args) == 0 {
		usage()
		return o, errors.New("select easyconnect, atrust or profiles")
	}
	o.protocol = args[0]
	if o.protocol == "--help" || o.protocol == "-h" {
		usage()
		return o, flag.ErrHelp
	}
	flags.StringVar(&o.host, "server", "", "campus gateway hostname")
	switch o.protocol {
	case "easyconnect", "atrust":
		flags.IntVar(&o.port, "port", 443, "campus gateway port")
		flags.Func("mobile", "private LAN IPv4 address for Shadowsocks", func(v string) error {
			ip, err := netip.ParseAddr(v)
			if err != nil || !ip.Is4() || !ip.IsPrivate() {
				return errors.New("use a private LAN IPv4 address")
			}
			o.mobile = ip
			return nil
		})
	case "profiles":
	default:
		return o, errors.New("unknown command, see synlink --help")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			usage()
		}
		return o, err
	}
	if flags.NArg() != 0 {
		return o, errors.New("unexpected positional arguments")
	}
	if len(o.host) > 253 || !hostname.MatchString(o.host) {
		return o, errors.New("--server requires a hostname without a URL scheme or port")
	}
	if o.protocol != "profiles" && (o.port < 1 || o.port > 65535) {
		return o, errors.New("invalid gateway port")
	}
	return o, nil
}

func writeProfiles(host string) error {
	const dir = "synlink-profiles"
	if err := clients.Write(dir, host); err != nil {
		return fmt.Errorf("cannot generate client profiles: %w", err)
	}
	fmt.Printf("Client profiles for %s written to ./%s/\n", host, dir)
	return nil
}

func run(o options) error {
	if o.protocol == "profiles" {
		return writeProfiles(o.host)
	}
	listeners, err := proxy.Listen(o.mobile)
	if err != nil {
		return fmt.Errorf("cannot open proxy listeners: %w", err)
	}
	defer listeners.Close()
	fmt.Printf("Connecting to %s using %s\n", o.address(), o.protocol)
	vpn, err := connect(o)
	if err != nil {
		return err
	}
	defer vpn.Close()
	ip, err := vpn.IP()
	if err != nil {
		return gatewayError("read VPN address", err)
	}
	conn, err := vpn.NewL3Conn()
	if err != nil {
		return gatewayError("open VPN tunnel", err)
	}
	stack, err := gvisor.New(ip, conn)
	if err != nil {
		return gatewayError("open VPN tunnel", err)
	}
	defer stack.Close()
	if updater, ok := vpn.(interface{ SetIPUpdateHandler(func(net.IP) error) }); ok {
		updater.SetIPUpdateHandler(stack.UpdateIP)
	}
	dialer := route.New(stack, vpn.Routes())
	defer dialer.Close()
	if err := writeProfiles(o.host); err != nil {
		fmt.Fprintln(os.Stderr, "Synlink:", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go stack.Run()
	done := make(chan error, 1)
	go func() { done <- listeners.Serve(ctx, os.Stdout, dialer.Dial) }()
	select {
	case err := <-done:
		return err
	case <-stack.Failed():
		stop()
		<-done
		return errors.New("VPN tunnel disconnected")
	}
}

func main() {
	o, err := parse(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err = run(o); err != nil {
		fmt.Fprintln(os.Stderr, "Synlink:", err)
		os.Exit(1)
	}
}
