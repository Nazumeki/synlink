package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"testing"
)

func TestTargets(t *testing.T) {
	for _, tc := range []struct {
		args, protocol string
		port           int
	}{
		{"atrust --server vpn.example", "atrust", 443},
		{"easyconnect --server vpn.example --port 8443", "easyconnect", 8443},
		{"atrust --server vpn.example --port 8443", "atrust", 8443},
		{"easyconnect --server vpn.example", "easyconnect", 443},
	} {
		o, err := parse(strings.Fields(tc.args), io.Discard)
		if err != nil || o.Host != "vpn.example" || o.Port != tc.port || o.Protocol != tc.protocol || o.Mobile.IsValid() {
			t.Errorf("%s: %+v, %v", tc.args, o, err)
		}
	}
	for _, args := range []string{"", "unknown", "campus --server vpn.example", "easyconnect", "atrust --port 1", "atrust", "atrust --server https://example.org", "easyconnect --server x:443", "atrust --server -x", "atrust --server a..b", "atrust --server x --port 65536", "easyconnect --server x --port 0"} {
		if _, err := parse(strings.Fields(args), io.Discard); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func TestHelpRequiresExplicitGateway(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"atrust", "--help"}, {"easyconnect", "-h"}, {"profiles", "-h"}} {
		var output strings.Builder
		_, err := parse(args, &output)
		if !errors.Is(err, flag.ErrHelp) || output.String() != "Usage: synlink <easyconnect|atrust> --server HOST [--port PORT] [--mobile LAN_IP]\n       synlink profiles --server HOST\n       synlink --version\n" {
			t.Errorf("%v: help %q, error %v", args, output.String(), err)
		}
	}
}

func TestOfflineProfiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range []string{"profiles", "profiles --server https://vpn.example.edu", "profiles --server vpn.example.edu --port 8443", "profiles --server vpn.example.edu --mobile 192.168.1.1"} {
		if _, err := parse(strings.Fields(args), io.Discard); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	o, err := parse([]string{"profiles", "--server", "vpn.example.edu"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := run(o); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("synlink-profiles/mihomo.yaml")
	if err != nil || !strings.Contains(string(data), "DOMAIN-SUFFIX,example.edu,Synlink") {
		t.Fatalf("missing campus profile: %v", err)
	}
}

func TestMobile(t *testing.T) {
	for ip, ok := range map[string]bool{"10.0.0.1": true, "172.16.0.1": true, "192.168.1.3": true, "127.0.0.1": false, "0.0.0.0": false, "8.8.8.8": false, "172.32.0.1": false, "fd00::1": false, "::ffff:192.168.1.1": false} {
		o, err := parse([]string{"atrust", "--server", "vpn.example", "--mobile", ip}, io.Discard)
		if (err == nil) != ok || (ok && o.Mobile.String() != ip) {
			t.Errorf("%s: %v", ip, err)
		}
	}
}
