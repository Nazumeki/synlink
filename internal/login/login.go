// Package login handles interactive sign-in for Synlink's VPN clients.
package login

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/term"

	"synlink/internal/atrust"
	"synlink/internal/atrust/auth"
	"synlink/internal/easyconnect"
	"synlink/internal/route"
)

// GatewayError describes a failure without exposing session URLs, cookies or response bodies.
func GatewayError(action string, err error) error {
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.As(err, &cert):
		return fmt.Errorf("cannot %s: untrusted gateway certificate, check the hostname and system trust store", action)
	case errors.As(err, &network) && network.Timeout():
		return fmt.Errorf("cannot %s: gateway timed out", action)
	case errors.Is(err, easyconnect.ErrCertRequired):
		return errors.New("this gateway requires a client certificate, use the vendor client")
	default:
		return fmt.Errorf("cannot %s, check the gateway, protocol and sign-in method", action)
	}
}

type terminal struct {
	in           io.Reader
	out          io.Writer
	readPassword func() ([]byte, error)
}

func (t terminal) ask(message string) (string, error) {
	fmt.Fprint(t.out, message)
	var answer string
	_, err := fmt.Fscanln(t.in, &answer)
	return answer, err
}

func (t terminal) usernamePassword() (string, string, error) {
	username, err := t.ask("Campus username: ")
	if err != nil || username == "" {
		return "", "", errors.New("campus username required")
	}
	fmt.Fprint(t.out, "Campus password: ")
	secret, err := t.readPassword()
	defer clear(secret)
	fmt.Fprintln(t.out)
	if err != nil {
		return "", "", errors.New("cannot read a hidden password, run Synlink in a terminal")
	}
	if len(secret) == 0 {
		return "", "", errors.New("campus password required")
	}
	return username, string(secret), nil
}

func (t terminal) atrustCredentials(methods []auth.AuthInfo) (auth.Credentials, error) {
	var choices []auth.AuthInfo
	for _, m := range methods {
		switch m.AuthType {
		case "auth/cas", "auth/httpsOauth2", "auth/psw", "auth/smsCheckCode":
			choices = append(choices, m)
			fmt.Fprintf(t.out, "%d. %q (%q, %s)\n", len(choices), m.AuthName, m.LoginDomain, m.AuthType)
		}
	}
	if len(choices) == 0 {
		return auth.Credentials{}, errors.New("no supported aTrust sign-in method, use the campus client")
	}
	fmt.Fprint(t.out, "Select your campus sign-in method: ")
	var i int
	if _, err := fmt.Fscanln(t.in, &i); err != nil || i < 1 || i > len(choices) {
		return auth.Credentials{}, errors.New("invalid sign-in selection")
	}
	method := choices[i-1]
	opt := auth.Credentials{AuthType: method.AuthType, Domain: method.LoginDomain}
	var err error
	switch method.AuthType {
	case "auth/psw":
		opt.Username, opt.Password, err = t.usernamePassword()
	case "auth/smsCheckCode":
		opt.Phone, err = t.ask("Phone number including country code: ")
		if err != nil || opt.Phone == "" {
			return auth.Credentials{}, errors.New("phone number required")
		}
	}
	return opt, err
}

// Session is the authenticated VPN connection used by the tunnel and router.
type Session interface {
	Close()
	IP() (net.IP, error)
	NewL3Conn() (io.ReadWriteCloser, error)
	Routes() route.Config
}

// Connect prompts for the selected gateway's credentials and starts a VPN session.
func Connect(protocol, host string, port int) (Session, error) {
	address := net.JoinHostPort(host, strconv.Itoa(port))
	fmt.Printf("Connecting to %s using %s\n", address, protocol)
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	t := terminal{
		in: os.Stdin, out: os.Stdout,
		readPassword: func() ([]byte, error) { return term.ReadPassword(int(os.Stdin.Fd())) },
	}
	var vpn Session
	var setupErr error
	switch protocol {
	case "atrust":
		server := host
		if port != 443 {
			server = address
		}
		session := auth.NewSession(server, dialer)
		defer session.Close()
		session.Prompt, session.Captcha = t.ask, t.browserCaptcha
		methods, err := session.GetAuthInfoList()
		if err != nil {
			return nil, GatewayError("load campus sign-in options", err)
		}
		credentials, err := t.atrustCredentials(methods)
		if err != nil {
			return nil, err
		}
		c := atrust.NewClient(dialer)
		vpn, setupErr = c, c.Setup(host, session, credentials)
	case "easyconnect":
		username, password, err := t.usernamePassword()
		if err != nil {
			return nil, err
		}
		c := easyconnect.NewClient(easyconnect.Options{
			Server: address, UnderlayDialer: dialer,
			Username: username, Password: password, Prompt: t.ask, Captcha: t.fileCaptcha,
		})
		vpn, setupErr = c, c.Setup()
	default:
		return nil, errors.New("unsupported gateway protocol")
	}
	if setupErr != nil {
		vpn.Close()
		return nil, GatewayError("establish the VPN session", setupErr)
	}
	return vpn, nil
}
