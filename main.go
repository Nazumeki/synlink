package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"syscall"

	"synlink/internal/app"
	"synlink/internal/login"
	"synlink/internal/profiles"
)

// Set by the release build with -ldflags "-X main.version=...".
var version = "dev"

func parse(args []string, out io.Writer) (app.Config, error) {
	var o app.Config
	flags := flag.NewFlagSet("synlink", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	usage := func() {
		fmt.Fprintln(out, "Usage: synlink <easyconnect|atrust> --server HOST [--port PORT] [--mobile LAN_IP]")
		fmt.Fprintln(out, "       synlink profiles --server HOST")
		fmt.Fprintln(out, "       synlink --version")
	}
	if len(args) == 0 {
		usage()
		return o, errors.New("select easyconnect, atrust or profiles")
	}
	o.Protocol = args[0]
	if o.Protocol == "--help" || o.Protocol == "-h" {
		usage()
		return o, flag.ErrHelp
	}
	flags.StringVar(&o.Host, "server", "", "campus gateway hostname")
	switch o.Protocol {
	case "easyconnect", "atrust":
		flags.IntVar(&o.Port, "port", 443, "campus gateway port")
		flags.Func("mobile", "private LAN IPv4 address for Shadowsocks", func(v string) error {
			ip, err := netip.ParseAddr(v)
			if err != nil {
				return errors.New("use a private LAN IPv4 address")
			}
			o.Mobile = ip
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
	if !app.ValidHost(o.Host) {
		return o, errors.New("--server requires a hostname without a URL scheme or port")
	}
	if o.Protocol != "profiles" {
		return o, o.Validate()
	}
	return o, nil
}

func writeProfiles(host string) error {
	const dir = "synlink-profiles"
	if err := profiles.Write(dir, host); err != nil {
		return fmt.Errorf("cannot generate client profiles: %w", err)
	}
	fmt.Printf("Client profiles for %s written to ./%s/\n", host, dir)
	return nil
}

func run(o app.Config) error {
	if o.Protocol == "profiles" {
		return writeProfiles(o.Host)
	}
	fmt.Printf("Connecting to %s:%d using %s\n", o.Host, o.Port, o.Protocol)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	defer signal.Stop(signals)
	return app.Run(ctx, o, login.Terminal(), func(ready app.Ready) {
		// Leave interrupts to the terminal while a blocking sign-in prompt is open.
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		go func() {
			select {
			case <-signals:
				cancel()
			case <-ctx.Done():
			}
		}()
		if err := writeProfiles(o.Host); err != nil {
			fmt.Fprintln(os.Stderr, "Synlink:", err)
		}
		ready.Endpoints.Print(os.Stdout)
	})
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("synlink", version)
		return
	}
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
