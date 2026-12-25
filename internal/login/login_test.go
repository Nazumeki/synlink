package login

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"synlink/internal/atrust/auth"
)

func TestLoginSelectionAndCredentials(t *testing.T) {
	methods := []auth.AuthInfo{
		{AuthType: "unsupported"},
		{AuthType: "auth/cas", LoginDomain: "SSO"},
		{AuthType: "auth/httpsOauth2"},
		{AuthType: "auth/smsCheckCode"},
		{AuthType: "auth/psw"},
	}
	for _, selection := range []string{"0", "5", "x", "3\n", "4\n"} {
		term := terminal{in: strings.NewReader(selection), out: io.Discard}
		if _, err := term.atrustCredentials(methods); err == nil {
			t.Errorf("accepted incomplete sign-in %q", selection)
		}
	}
	if _, err := (terminal{}).atrustCredentials(methods[:1]); err == nil {
		t.Error("accepted unsupported method")
	}
	for i, input := range []string{"1\n", "2\n", "3\n+12345678\n", "4\nstudent\n"} {
		var out strings.Builder
		term := terminal{
			in: strings.NewReader(input), out: &out,
			readPassword: func() ([]byte, error) {
				if i != 3 {
					t.Fatal("unexpected password prompt")
				}
				return []byte("private password"), nil
			},
		}
		got, err := term.atrustCredentials(methods)
		m := methods[i+1]
		want := auth.Credentials{AuthType: m.AuthType, Domain: m.LoginDomain}
		switch m.AuthType {
		case "auth/smsCheckCode":
			want.Phone = "+12345678"
		case "auth/psw":
			want.Username, want.Password = "student", "private password"
		}
		if err != nil || got != want || strings.Contains(out.String(), "unsupported") || strings.Contains(out.String(), "private password") {
			t.Errorf("incorrect sign-in for %s: %v", m.AuthType, err)
		}
	}
}

func TestPasswordPrompt(t *testing.T) {
	for _, tc := range []struct {
		password string
		err      error
	}{
		{"", nil},
		{"partial", errors.New("terminal failure")},
		{"secret", nil},
	} {
		buf := []byte(tc.password)
		term := terminal{
			in: strings.NewReader("student\n"), out: io.Discard,
			readPassword: func() ([]byte, error) { return buf, tc.err },
		}
		user, password, err := term.usernamePassword()
		if tc.err != nil || tc.password == "" {
			if err == nil || password != "" {
				t.Error("accepted invalid password")
			}
		} else if err != nil || user != "student" || password != tc.password {
			t.Error("incorrect credentials")
		}
		if strings.Trim(string(buf), "\x00") != "" {
			t.Error("password buffer was not cleared")
		}
	}
}

func TestPrivateGatewayErrors(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://example.org/?ticket=secret", Err: errors.New("SID: secret")}
	if strings.Contains(GatewayError("sign in", err).Error(), "secret") {
		t.Fatal("leaked private gateway response")
	}
}

func TestUntrustedGateway(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") }))
	defer s.Close()
	addr := s.Listener.Addr().(*net.TCPAddr)
	if _, err := Connect("atrust", addr.IP.String(), addr.Port); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("expected certificate error, got %v", err)
	}
}
