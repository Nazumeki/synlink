// Package login handles interactive sign-in for Synlink's VPN clients.
package login

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"synlink/internal/atrust"
	"synlink/internal/atrust/auth"
	"synlink/internal/easyconnect"
	"synlink/internal/route"
)

var (
	ErrUntrustedGateway  = errors.New("untrusted gateway certificate, check the hostname and system trust store")
	ErrGatewayTimeout    = errors.New("gateway timed out")
	ErrClientCertificate = errors.New("this gateway requires a client certificate, use the vendor client")
	ErrNoSignInMethod    = errors.New("no supported aTrust sign-in method, use the campus client")
)

// GatewayError describes a failure without exposing session URLs, cookies or response bodies.
func GatewayError(action string, err error) error {
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.As(err, &cert):
		return fmt.Errorf("cannot %s: %w", action, ErrUntrustedGateway)
	case errors.As(err, &network) && network.Timeout():
		return fmt.Errorf("cannot %s: %w", action, ErrGatewayTimeout)
	case errors.Is(err, easyconnect.ErrCertRequired):
		return ErrClientCertificate
	default:
		return fmt.Errorf("cannot %s, check the gateway, protocol and sign-in method", action)
	}
}

// Session is the authenticated VPN connection used by the tunnel and router.
type Session interface {
	Close()
	IP() (net.IP, error)
	NewL3Conn() (io.ReadWriteCloser, error)
	Routes() route.Config
}

// Request contains only the information needed to present the current step.
// In particular, a method list never includes the gateway's session URLs.
type Request struct {
	Kind    string   `json:"kind"`
	Methods []Method `json:"methods,omitempty"`
	Code    string   `json:"code,omitempty"`
	URL     string   `json:"url,omitempty"`
	Image   []byte   `json:"image,omitempty"`
}

type Method struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
	Type   string `json:"type"`
}

type Reply struct {
	Value    string             `json:"value"`
	Password string             `json:"password,omitempty"`
	Session  *auth.SavedSession `json:"session,omitempty"`
	Remember bool               `json:"remember,omitempty"`
}

type Prompt func(Request) (Reply, error)

func (ask Prompt) value(r Request) (string, error) {
	a, err := ask(r)
	if err == nil && a.Value == "" {
		return "", errors.New("sign-in answer required")
	}
	return a.Value, err
}

func (ask Prompt) credentials() (Reply, error) {
	a, err := ask(Request{Kind: "credentials"})
	if err == nil && (a.Value == "" || a.Password == "") {
		return Reply{}, errors.New("campus username and password required")
	}
	return a, err
}

func atrustCredentials(ask Prompt, methods []auth.AuthInfo) (auth.Credentials, error) {
	var choices []Method
	for _, m := range methods {
		switch m.AuthType {
		case "auth/cas", "auth/httpsOauth2", "auth/psw", "auth/smsCheckCode":
			choices = append(choices, Method{m.AuthName, m.LoginDomain, m.AuthType})
		}
	}
	if len(choices) == 0 {
		return auth.Credentials{}, ErrNoSignInMethod
	}
	selection, err := ask(Request{Kind: "method", Methods: choices})
	if err != nil {
		return auth.Credentials{}, err
	}
	i, err := strconv.Atoi(selection.Value)
	if err != nil || i < 1 || i > len(choices) {
		return auth.Credentials{}, errors.New("invalid sign-in selection")
	}
	method := choices[i-1]
	opt := auth.Credentials{AuthType: method.Type, Domain: method.Domain}
	switch method.Type {
	case "auth/cas", "auth/httpsOauth2":
		opt.Saved = selection.Session
	case "auth/psw":
		a, err := ask.credentials()
		if err != nil {
			return auth.Credentials{}, err
		}
		opt.Username, opt.Password = a.Value, a.Password
	case "auth/smsCheckCode":
		opt.Phone, err = ask.value(Request{Kind: "phone"})
	}
	return opt, err
}

// Connect prompts for the selected gateway's credentials and starts a VPN session.
func Connect(ctx context.Context, protocol, host string, port int, ask Prompt) (Session, *auth.SavedSession, error) {
	address := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	code := func(kind string) (string, error) {
		return ask.value(Request{Kind: "code", Code: kind})
	}
	var vpn Session
	var saved *auth.SavedSession
	var setupErr error
	switch protocol {
	case "atrust":
		server := host
		if port != 443 {
			server = address
		}
		session := auth.NewSession(ctx, server, dialer)
		defer session.Close()
		session.Prompt = code
		session.Captcha = func(image []byte) (string, error) {
			return ask.value(Request{Kind: "points", Image: image})
		}
		methods, err := session.GetAuthInfoList()
		if err != nil {
			return nil, nil, GatewayError("load campus sign-in options", err)
		}
		credentials, err := atrustCredentials(ask, methods)
		if err != nil {
			return nil, nil, err
		}
		remember := credentials.Saved != nil
		session.Browser = func(url string) (string, error) {
			reply, err := ask(Request{Kind: "browser", URL: url})
			remember = reply.Remember
			return reply.Value, err
		}
		c := atrust.NewClient(ctx, dialer)
		vpn, setupErr = c, c.Setup(host, session, credentials)
		if remember && setupErr == nil {
			saved = session.SavedSignIn(credentials)
		}
	case "easyconnect":
		a, err := ask.credentials()
		if err != nil {
			return nil, nil, err
		}
		c := easyconnect.NewClient(ctx, easyconnect.Options{
			Server: address, UnderlayDialer: dialer,
			Username: a.Value, Password: a.Password, Prompt: code,
			Captcha: func(image []byte) (string, error) {
				return ask.value(Request{Kind: "image", Image: image})
			},
		})
		vpn, setupErr = c, c.Setup()
	default:
		return nil, nil, errors.New("unsupported gateway protocol")
	}
	if setupErr != nil {
		vpn.Close()
		return nil, nil, GatewayError("establish the VPN session", setupErr)
	}
	return vpn, saved, nil
}
