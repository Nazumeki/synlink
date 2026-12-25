package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"synlink/internal/atrust"
	"synlink/internal/atrust/auth"
	"synlink/internal/easyconnect"
	"synlink/internal/route"
)

// Gateway errors may include session URLs, cookies or raw response bodies.
func gatewayError(action string, err error) error {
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

func chooseLogin(methods []auth.AuthInfo, in io.Reader, out io.Writer) (auth.AuthInfo, error) {
	var choices []auth.AuthInfo
	for _, m := range methods {
		switch m.AuthType {
		case "auth/cas", "auth/httpsOauth2", "auth/psw", "auth/smsCheckCode":
			choices = append(choices, m)
			fmt.Fprintf(out, "%d. %q (%q, %s)\n", len(choices), m.AuthName, m.LoginDomain, m.AuthType)
		}
	}
	if len(choices) == 0 {
		return auth.AuthInfo{}, errors.New("no supported aTrust sign-in method, use the campus client")
	}
	fmt.Fprint(out, "Select your campus sign-in method: ")
	var i int
	if _, err := fmt.Fscanln(in, &i); err != nil || i < 1 || i > len(choices) {
		return auth.AuthInfo{}, errors.New("invalid sign-in selection")
	}
	return choices[i-1], nil
}

func prompt(method auth.AuthInfo, in io.Reader, out io.Writer, password func() ([]byte, error)) (auth.Credentials, error) {
	opt := auth.Credentials{AuthType: method.AuthType, Domain: method.LoginDomain}
	switch method.AuthType {
	case "auth/psw":
		fmt.Fprint(out, "Campus username: ")
		if _, err := fmt.Fscanln(in, &opt.Username); err != nil || opt.Username == "" {
			return opt, errors.New("campus username required")
		}
		fmt.Fprint(out, "Campus password: ")
		secret, err := password()
		fmt.Fprintln(out)
		if err != nil {
			return opt, errors.New("cannot read a hidden password, run Synlink in a terminal")
		}
		if len(secret) == 0 {
			return opt, errors.New("campus password required")
		}
		opt.Password = string(secret)
		clear(secret)
	case "auth/smsCheckCode":
		fmt.Fprint(out, "Phone number including country code: ")
		if _, err := fmt.Fscanln(in, &opt.Phone); err != nil || strings.TrimSpace(opt.Phone) == "" {
			return opt, errors.New("phone number required")
		}
	}
	return opt, nil
}

type vpnSession interface {
	Close()
	IP() (net.IP, error)
	NewL3Conn() (io.ReadWriteCloser, error)
	Routes() route.Config
}

func ask(message string) (string, error) {
	fmt.Print(message)
	var answer string
	_, err := fmt.Scanln(&answer)
	return answer, err
}

func connect(o options) (vpnSession, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	password := func() ([]byte, error) { return term.ReadPassword(int(os.Stdin.Fd())) }
	var vpn vpnSession
	var setupErr error
	switch o.protocol {
	case "atrust":
		server := o.host
		if o.port != 443 {
			server = o.address()
		}
		session := auth.NewSession(server, dialer)
		defer session.Close()
		session.Prompt, session.Captcha = ask, serveCaptchaInBrowser
		methods, err := session.GetAuthInfoList()
		if err != nil {
			return nil, gatewayError("load campus sign-in options", err)
		}
		method, err := chooseLogin(methods, os.Stdin, os.Stdout)
		if err != nil {
			return nil, err
		}
		credentials, err := prompt(method, os.Stdin, os.Stdout, password)
		if err != nil {
			return nil, err
		}
		c := atrust.NewClient(dialer)
		vpn, setupErr = c, c.Setup(o.host, session, credentials)
	case "easyconnect":
		credentials, err := prompt(auth.AuthInfo{AuthType: "auth/psw"}, os.Stdin, os.Stdout, password)
		if err != nil {
			return nil, err
		}
		c := easyconnect.NewClient(easyconnect.Options{
			Server: o.address(), UnderlayDialer: dialer, Username: credentials.Username, Password: credentials.Password, Prompt: ask, Captcha: fileCaptcha,
		})
		vpn, setupErr = c, c.Setup()
	default:
		return nil, errors.New("unsupported gateway protocol")
	}
	if setupErr != nil {
		vpn.Close()
		return nil, gatewayError("establish the VPN session", setupErr)
	}
	return vpn, nil
}
