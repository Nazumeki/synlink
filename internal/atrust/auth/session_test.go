package auth

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginReturnsRefreshedCookiesForExistingSession(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/passport/v1/public/authConfig":
			cookie, err := r.Cookie("sid")
			if err == http.ErrNoCookie {
				http.SetCookie(w, &http.Cookie{Name: "sid", Value: "stored-session-cookie", Path: "/"})
				fmt.Fprint(w, `{"data":{"authServerInfoList":[{"authType":"auth/cas","loginDomain":"campus"}]}}`)
				return
			}
			if err != nil || cookie.Value != "stored-session-cookie" {
				t.Errorf("authConfig sid cookie = %#v, %v", cookie, err)
			}
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "refreshed-session-cookie", Path: "/"})
			fmt.Fprint(w, "{\"data\":{\"isLogin\":1,\"csrfToken\":\"csrf\"}}")
		case "/passport/v1/user/onlineInfo":
			fmt.Fprint(w, "{\"code\":0,\"data\":{\"username\":\"student\"}}")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	session := newTLSTestSession(server)
	methods, err := session.GetAuthInfoList()
	if err != nil || len(methods) != 1 {
		t.Fatalf("methods: %v, %v", methods, err)
	}
	result, err := session.Login(Credentials{AuthType: "auth/cas", Domain: "campus"}, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if result.Username != "student" {
		t.Fatalf("Username = %q, want student", result.Username)
	}
	if result.SID != "refreshed-session-cookie" {
		t.Fatalf("SID = %q, want refreshed-session-cookie", result.SID)
	}
}

func newTLSTestSession(server *httptest.Server) *Session {
	s := NewSession(strings.TrimPrefix(server.URL, "https://"), &net.Dialer{})
	s.client.Transport = server.Client().Transport
	return s
}
