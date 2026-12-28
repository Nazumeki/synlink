package auth

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBrowserSessionLifecycle(t *testing.T) {
	const config = `{"data":{"authServerInfoList":[{"authType":"auth/httpsOauth2","loginDomain":"campus","loginUrl":"https://id.example/sign-in?state=expected"}]}}`
	issue := func(w http.ResponseWriter, value string) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: value, Path: "/", Secure: true, HttpOnly: true, MaxAge: 600})
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/passport/v1/public/authConfig":
			c, err := r.Cookie("sid")
			switch {
			case err == http.ErrNoCookie:
				fmt.Fprint(w, config)
			case c.Value == "first":
				issue(w, "rotated")
				fmt.Fprint(w, `{"data":{"isLogin":1}}`)
			case c.Value == "rotated":
				w.WriteHeader(http.StatusUnauthorized)
			default:
				t.Error("unexpected cookie")
			}
		case "/passport/v1/auth/httpsOauth2":
			if r.Header.Get("Cookie") != "" {
				t.Error("revoked session reached the callback")
			}
			w.Header().Set("Location", "https://"+r.Host+"/portal/shortcut.html?data="+url.QueryEscape(`{"ticket":"single-use"}`))
			w.WriteHeader(http.StatusFound)
		case "/controller/v1/public/reportEnv":
			fmt.Fprint(w, `{"code":0}`)
		case "/passport/v1/auth/authCheck":
			issue(w, "first")
			fmt.Fprint(w, `{"code":0}`)
		case "/passport/v1/user/onlineInfo":
			fmt.Fprint(w, `{"code":0,"data":{"username":"student"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	method := Credentials{AuthType: "auth/httpsOauth2", Domain: "campus"}
	for i, want := range []string{"first", "rotated", "first"} {
		s := newTLSTestSession(server)
		browser := false
		s.Browser = func(raw string) (string, error) {
			browser = true
			return server.URL + "/passport/v1/auth/httpsOauth2?state=expected&code=one-time", nil
		}
		if _, err := s.GetAuthInfoList(); err != nil {
			t.Fatal(err)
		}
		result, err := s.Login(method, "device")
		if err != nil || result.SID != want || browser != (i != 1) {
			t.Fatalf("login %d, browser %v, err %v", i, browser, err)
		}
		method.Saved = s.SavedSignIn(method)
		if method.Saved == nil || method.Saved.SID != want || method.Saved.Expires > time.Now().Unix()+600 {
			t.Fatalf("incorrect persisted session after login %d", i)
		}
		s.Close()
	}
}

func TestSaveOnlyPersistentSecureGatewayCookie(t *testing.T) {
	s := NewSession(t.Context(), "vpn.example", &net.Dialer{})
	defer s.Close()
	method := Credentials{AuthType: "auth/cas", Domain: "campus"}
	u := &url.URL{Scheme: "https", Host: s.baseHost}
	for _, tc := range []struct {
		attributes string
		want       bool
	}{
		{"Path=/; Secure; Max-Age=9999999", true},
		{"Path=/; Secure", false},
		{"Path=/; Max-Age=600", false},
		{"Path=/; Secure; Max-Age=0", false},
		{"Path=/; Secure; Expires=Mon, 01 Jan 2001 00:00:00 GMT", false},
		{"Path=/; Secure; Expires=Fri, 01 Jan 2100 00:00:00 GMT", true},
		{"Path=/; Secure; Domain=example; Max-Age=600", false},
		{"Path=/passport; Secure; Max-Age=600", false},
		{"Path=/; Secure; Partitioned; Max-Age=600", false},
	} {
		cookie, err := http.ParseSetCookie("sid=test; " + tc.attributes)
		if err != nil {
			t.Fatal(err)
		}
		s.client.Jar.SetCookies(u, []*http.Cookie{cookie})
		saved := s.SavedSignIn(method)
		if (saved != nil) != tc.want || (saved != nil && saved.Expires > time.Now().Unix()+sessionLimit) {
			t.Error(tc.attributes)
		}
	}
}

func TestRestoreRequiresExactGatewayAndMethod(t *testing.T) {
	s := NewSession(t.Context(), "vpn.example:8443", &net.Dialer{})
	defer s.Close()
	expiry := time.Now().Unix() + 60
	for _, saved := range []SavedSession{
		{"vpn.example", "auth/cas", "campus", "session", expiry},
		{"other.example:8443", "auth/cas", "campus", "session", expiry},
		{s.baseHost, "auth/httpsOauth2", "campus", "session", expiry},
		{s.baseHost, "auth/cas", "other", "session", expiry},
		{s.baseHost, "auth/cas", "campus", "session", expiry - 60},
		{s.baseHost, "auth/cas", "campus", "session", expiry + sessionLimit},
		{s.baseHost, "auth/cas", "campus", "invalid;value", expiry},
	} {
		if s.restore(Credentials{AuthType: "auth/cas", Domain: "campus", Saved: &saved}) {
			t.Error("restored expired, malformed or unrelated session")
		}
	}
}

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
	s := NewSession(context.Background(), strings.TrimPrefix(server.URL, "https://"), &net.Dialer{})
	s.client.Transport = server.Client().Transport
	return s
}
