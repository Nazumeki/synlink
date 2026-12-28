package auth

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

const sessionLimit = 24 * 60 * 60 // seconds

// SavedSession is a gateway-issued, persistent browser sign-in. Authorization
// codes, CAS tickets, CSRF tokens and session-only cookies never enter it.
type SavedSession struct {
	Server   string `json:"server"`
	AuthType string `json:"type"`
	Domain   string `json:"domain"`
	SID      string `json:"sid"`
	Expires  int64  `json:"expires"`
}

// Cookies() omits expiry and security attributes. Keep the current sid's
// persistence policy when it is issued, including replacements and deletions.
type portalJar struct {
	*cookiejar.Jar
	mu      sync.Mutex
	sid     string
	expires int64
}

func newPortalJar() *portalJar {
	jar, _ := cookiejar.New(nil)
	return &portalJar{Jar: jar}
}

func (j *portalJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Jar.SetCookies(u, cookies)
	for _, c := range cookies {
		if c.Name != "sid" {
			continue
		}
		j.sid, j.expires = "", 0
		if u.Scheme != "https" || !c.Secure || c.Partitioned || c.Path != "/" || c.Value == "" ||
			c.MaxAge < 0 || (c.Domain != "" && !strings.EqualFold(strings.TrimPrefix(c.Domain, "."), u.Hostname())) {
			continue
		}
		now := time.Now().Unix()
		expires := c.Expires.Unix()
		if c.MaxAge > 0 {
			expires = now + int64(min(c.MaxAge, sessionLimit))
		}
		if expires > now {
			j.sid, j.expires = c.Value, min(expires, now+sessionLimit)
		}
	}
}

func (s *Session) resetPortal() {
	s.client.Jar = newPortalJar()
	s.csrfToken = ""
}

func (s *Session) restore(method Credentials) bool {
	saved := method.Saved
	now := time.Now().Unix()
	if saved == nil || (method.AuthType != "auth/httpsOauth2" && method.AuthType != "auth/cas") ||
		!strings.EqualFold(saved.Server, s.baseHost) || saved.AuthType != method.AuthType ||
		saved.Domain != method.Domain || saved.SID == "" ||
		saved.Expires <= now || saved.Expires > now+sessionLimit {
		return false
	}
	cookie := &http.Cookie{Name: "sid", Value: saved.SID, Path: "/", Secure: true,
		HttpOnly: true, Expires: time.Unix(saved.Expires, 0)}
	if cookie.Valid() != nil {
		return false
	}
	s.resetPortal()
	s.client.Jar.SetCookies(&url.URL{Scheme: "https", Host: s.baseHost}, []*http.Cookie{cookie})
	return true
}

// SavedSignIn is called only after the gateway confirms the session and the
// client finishes setup. Check the live jar in case the gateway rotated sid.
func (s *Session) SavedSignIn(method Credentials) *SavedSession {
	jar := s.client.Jar.(*portalJar)
	jar.mu.Lock()
	defer jar.mu.Unlock()
	if (method.AuthType != "auth/httpsOauth2" && method.AuthType != "auth/cas") ||
		jar.sid == "" || jar.expires <= time.Now().Unix() {
		return nil
	}
	for _, c := range jar.Cookies(&url.URL{Scheme: "https", Host: s.baseHost}) {
		if c.Name == "sid" && c.Value == jar.sid {
			return &SavedSession{Server: strings.ToLower(s.baseHost), AuthType: method.AuthType, Domain: method.Domain,
				SID: jar.sid, Expires: jar.expires}
		}
	}
	return nil
}
