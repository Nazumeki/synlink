package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

func (s *Session) browserLogin(method AuthInfo) error {
	signIn, err := url.Parse(method.LoginURL)
	if err != nil || signIn.Scheme != "https" || signIn.Host == "" || signIn.User != nil {
		return errors.New("invalid sign-in URL")
	}
	callback, err := s.Prompt(fmt.Sprintf("Open %s to sign in.\nPaste the callback URL: ", signIn.String()))
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodGet, callback, nil)
	if err != nil || !validCallback(req.URL, s.baseHost, method.AuthType) {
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

func validCallback(u *url.URL, host, method string) bool {
	if u.Scheme != "https" || u.Host != host || u.User != nil || u.Path != "/passport/v1/"+method {
		return false
	}
	switch method {
	case "auth/cas":
		return u.Query().Get("ticket") != ""
	case "auth/httpsOauth2":
		return u.Query().Get("code") != ""
	default:
		return false
	}
}
