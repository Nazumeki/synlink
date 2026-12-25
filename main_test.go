package main

import (
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"synlink/internal/atrust/auth"
)

func TestTargets(t *testing.T) {
	for _, tc := range []struct{ args, protocol, addr string }{
		{"atrust --server vpn.example", "atrust", "vpn.example:443"},
		{"easyconnect --server vpn.example --port 8443", "easyconnect", "vpn.example:8443"},
		{"atrust --server vpn.example --port 8443", "atrust", "vpn.example:8443"},
		{"easyconnect --server vpn.example", "easyconnect", "vpn.example:443"},
	} {
		o, err := parse(strings.Fields(tc.args), io.Discard)
		if err != nil || o.address() != tc.addr || o.protocol != tc.protocol || o.mobile.IsValid() {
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
		if !errors.Is(err, flag.ErrHelp) || output.String() != "Usage: synlink <easyconnect|atrust> --server HOST [--port PORT] [--mobile LAN_IP]\n       synlink profiles --server HOST\n" {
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
		if (err == nil) != ok || (ok && o.mobile.String() != ip) {
			t.Errorf("%s: %v", ip, err)
		}
	}
}

func TestLoginSelectionAndCredentials(t *testing.T) {
	methods := []auth.AuthInfo{{AuthType: "unsupported"}, {AuthType: "auth/cas", LoginDomain: "SSO"}, {AuthType: "auth/httpsOauth2"}, {AuthType: "auth/smsCheckCode"}, {AuthType: "auth/psw"}}
	for _, selection := range []string{"0", "5", "x"} {
		if _, err := chooseLogin(methods, strings.NewReader(selection), io.Discard); err == nil {
			t.Error("accepted invalid selection")
		}
	}
	if _, err := chooseLogin(methods[:1], strings.NewReader("1"), io.Discard); err == nil {
		t.Error("accepted unsupported method")
	}
	for i, choice := range []string{"1", "2", "3", "4"} {
		var out strings.Builder
		m, err := chooseLogin(methods, strings.NewReader(choice+"\n"), &out)
		if err != nil || m != methods[i+1] || strings.Contains(out.String(), "unsupported") {
			t.Fatal("incorrect login choices")
		}
		p, err := prompt(m, strings.NewReader("student\n"), &out, func() ([]byte, error) {
			if i != 3 {
				t.Fatal("unexpected password prompt")
			}
			return []byte("private password"), nil
		})
		if err != nil || p.Domain != m.LoginDomain || p.AuthType != m.AuthType || strings.Contains(out.String(), "private password") {
			t.Fatal("bad login options")
		}
		wantPassword := ""
		if i == 3 {
			wantPassword = "private password"
		}
		if p.Password != wantPassword || (i == 2) != (p.Phone == "student") {
			t.Fatal("incorrect credentials")
		}
	}
}

func TestPrivateGatewayErrors(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://example.org/?ticket=secret", Err: errors.New("SID: secret")}
	if strings.Contains(gatewayError("sign in", err).Error(), "secret") {
		t.Fatal("leaked private gateway response")
	}
}

func TestUntrustedGateway(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") }))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	o, err := parse([]string{"atrust", "--server", u.Hostname(), "--port", u.Port()}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = connect(o); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("expected certificate error, got %v", err)
	}
}
