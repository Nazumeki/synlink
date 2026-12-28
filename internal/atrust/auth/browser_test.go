package auth

import (
	"net"
	"net/url"
	"testing"
)

func TestInvalidBrowserLinksNeverReachPrompt(t *testing.T) {
	s := NewSession(t.Context(), "vpn.example", &net.Dialer{})
	defer s.Close()
	s.Browser = func(string) (string, error) {
		t.Fatal("opened invalid sign-in link")
		return "", nil
	}
	for _, raw := range []string{
		"http://id.example/login", "https://user@id.example/login",
		"https://id.example/login?state=first&state=second",
		"https://id.example/login?state=", "https://id.example/login?state=%xx",
		"https://id.example/login?name=bad value", "file:///id.example",
	} {
		if err := s.browserLogin(AuthInfo{AuthType: "auth/httpsOauth2", LoginURL: raw}); err == nil {
			t.Error("accepted invalid browser link")
		}
	}
}

func TestCallbackMatchesLogin(t *testing.T) {
	for _, tc := range []struct {
		raw, method string
		valid       bool
	}{
		{"https://vpn.example/passport/v1/auth/cas?ticket=test", "auth/cas", true},
		{"https://VPN.example:443/passport/v1/auth/cas?ticket=test", "auth/cas", true},
		{"https://vpn.example/passport/v1/auth/httpsOauth2?code=test", "auth/httpsOauth2", true},
		{"https://vpn.example/passport/v1/auth/cas?ticket=test", "auth/httpsOauth2", false},
		{"http://vpn.example/passport/v1/auth/cas?ticket=test", "auth/cas", false},
		{"https://elsewhere.example/passport/v1/auth/cas?ticket=test", "auth/cas", false},
		{"https://vpn.example/passport/v1/auth/cas", "auth/cas", false},
	} {
		u, err := url.Parse(tc.raw)
		if err != nil || validCallback(u, "vpn.example", tc.method, "") != tc.valid {
			t.Error(tc.raw)
		}
	}
}

func TestPortalRedirect(t *testing.T) {
	const data = "data=%7B%22ticket%22%3A%22once%22%7D"
	const portal = "https://vpn.example/portal/shortcut.html?"
	for raw, valid := range map[string]bool{
		portal + data:               true,
		portal + data + "&" + data:  false,
		portal + data + "#fragment": false,
		"https://user@vpn.example/portal/shortcut.html?" + data:  false,
		"https://vpn.example:8443/portal/shortcut.html?" + data:  false,
		"https://elsewhere.example/portal/shortcut.html?" + data: false,
		"https://vpn.example/portal%2fshortcut.html?" + data:     false,
	} {
		ticket, err := parsePortalTicketFromRedirect(raw, "vpn.example")
		if (err == nil) != valid || (valid && ticket != "once") {
			t.Error(raw)
		}
	}
}

func TestOAuthCallbackIsBoundToRequest(t *testing.T) {
	const base = "https://vpn.example:8443/passport/v1/auth/httpsOauth2"
	for raw, want := range map[string]bool{
		base + "?code=one&state=abc":                                                    true,
		base + "?code=one":                                                              false,
		base + "?code=one&state=xyz":                                                    false,
		base + "?code=one&state=abc&state=abc":                                          false,
		base + "?code=one&code=two&state=abc":                                           false,
		base + "?code=one&state=abc&ticket=two":                                         false,
		base + "?code=one&state=abc&error=denied":                                       false,
		base + "?code=one&state=abc#token":                                              false,
		base + "?code=one&state=abc&extra=%XX":                                          false,
		"https://vpn.example/passport/v1/auth/httpsOauth2?code=one&state=abc":           false,
		"https://vpn.example:8443/passport/v1/auth%2fhttpsOauth2?code=one&state=abc":    false,
		"https://user@vpn.example:8443/passport/v1/auth/httpsOauth2?code=one&state=abc": false,
	} {
		u, err := url.Parse(raw)
		if err != nil || validCallback(u, "vpn.example:8443", "auth/httpsOauth2", "abc") != want {
			t.Error(raw)
		}
	}
}
