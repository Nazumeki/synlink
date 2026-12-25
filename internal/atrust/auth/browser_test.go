package auth

import (
	"net/url"
	"testing"
)

func TestCallbackMatchesLogin(t *testing.T) {
	for _, tc := range []struct {
		raw, method string
		valid       bool
	}{
		{"https://vpn.example/passport/v1/auth/cas?ticket=test", "auth/cas", true},
		{"https://vpn.example/passport/v1/auth/httpsOauth2?code=test", "auth/httpsOauth2", true},
		{"https://vpn.example/passport/v1/auth/cas?ticket=test", "auth/httpsOauth2", false},
		{"http://vpn.example/passport/v1/auth/cas?ticket=test", "auth/cas", false},
		{"https://elsewhere.example/passport/v1/auth/cas?ticket=test", "auth/cas", false},
		{"https://vpn.example/passport/v1/auth/cas", "auth/cas", false},
	} {
		u, err := url.Parse(tc.raw)
		if err != nil || validCallback(u, "vpn.example", tc.method) != tc.valid {
			t.Error(tc.raw)
		}
	}
}
