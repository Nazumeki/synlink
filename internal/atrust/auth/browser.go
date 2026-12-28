package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (s *Session) browserLogin(method AuthInfo) error {
	signIn, err := url.Parse(method.LoginURL)
	if err != nil || signIn.Scheme != "https" || signIn.Hostname() == "" || signIn.User != nil ||
		strings.ContainsAny(method.LoginURL, "\\ \t\r\n") {
		return errors.New("invalid sign-in URL")
	}
	params, err := url.ParseQuery(signIn.RawQuery)
	if err != nil || len(params["state"]) > 1 || (params.Has("state") && params.Get("state") == "") {
		return errors.New("invalid sign-in URL")
	}
	callback, err := s.Browser(signIn.String())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, callback, nil)
	if err != nil || !validCallback(req.URL, s.baseHost, method.AuthType, params.Get("state")) {
		return errors.New("invalid sign-in callback")
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("x-csrf-token", s.csrfToken)
	req.Header.Set("x-sdp-traceid", traceID())
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return fmt.Errorf("unexpected callback status %d", resp.StatusCode)
	}
	s.ticket, err = parsePortalTicketFromRedirect(resp.Header.Get("Location"), s.baseHost)
	if err != nil {
		return err
	}
	_, _, err = s.authConfig(true, false)
	return err
}

func portalURL(u *url.URL, host, path string) bool {
	return u.Scheme == "https" && u.User == nil && u.Fragment == "" && u.EscapedPath() == path &&
		(strings.EqualFold(u.Host, host) || (!strings.Contains(host, ":") && strings.EqualFold(u.Host, host+":443")))
}

func validCallback(u *url.URL, host, method, state string) bool {
	if !portalURL(u, host, "/passport/v1/"+method) {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Has("error") || len(q["state"]) > 1 || (state != "" && q.Get("state") != state) {
		return false
	}
	switch method {
	case "auth/cas":
		return len(q["ticket"]) == 1 && strings.TrimSpace(q.Get("ticket")) != "" && !q.Has("code")
	case "auth/httpsOauth2":
		return len(q["code"]) == 1 && strings.TrimSpace(q.Get("code")) != "" && !q.Has("ticket")
	default:
		return false
	}
}
