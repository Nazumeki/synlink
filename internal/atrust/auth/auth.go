package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	mathrand "math/rand"
	"net"
	"net/http"
	"net/url"
	"time"
)

const (
	UserAgent    = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) aTrustTray/2.4.10.50 Chrome/83.0.4103.94 Electron/9.0.2 Safari/537.36 aTrustTray-Linux-Plat-Ubuntu-x64 SPCClientType"
	maxAttempts  = 5
	maxAuthSteps = 8
)

func sharedParams(extra url.Values) url.Values {
	params := url.Values{"clientType": {"SDPClient"}, "platform": {"Linux"}, "lang": {"en-US"}}
	for key, values := range extra {
		params[key] = values
	}
	return params
}

type ServerVersionInfo struct {
	Code int `json:"code"`
	Data struct {
		Capacities struct {
			ZeroRTT struct {
				Version string `json:"version"`
			} `json:"zeroRTT"`
		} `json:"capacities"`
		Options struct {
			Tun0RTT struct {
				Enable bool `json:"enable"`
			} `json:"tun0rtt"`
		} `json:"options"`
	} `json:"data"`
}

func ParseServerVersionInfo(data []byte) (ServerVersionInfo, error) {
	var info ServerVersionInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return info, fmt.Errorf("failed to parse aTrust server manifest: %w", err)
	}
	if info.Code != 0 {
		return info, fmt.Errorf("aTrust server manifest failed with code %d", info.Code)
	}
	return info, nil
}

func (i ServerVersionInfo) TCPTunnelZeroRTT() bool {
	return i.Data.Capacities.ZeroRTT.Version != "" && i.Data.Options.Tun0RTT.Enable
}

type Session struct {
	Prompt   func(string) (string, error)
	Browser  func(string) (string, error)
	Captcha  func([]byte) (string, error)
	ctx      context.Context
	client   *http.Client
	deviceID string
	username string

	baseHost string
	baseURL  string

	rid            string
	env            string
	csrfToken      string
	pubKey         string
	pubKeyExp      string
	antiReplayRand string
	ticket         string
}

func NewSession(ctx context.Context, server string, dialer *net.Dialer) *Session {
	tr := &http.Transport{DialContext: dialer.DialContext}
	client := &http.Client{Transport: tr, Jar: newPortalJar(), Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	return &Session{
		ctx:      ctx,
		client:   client,
		baseHost: server,
		baseURL:  "https://" + server,
		rid:      base64.StdEncoding.EncodeToString([]byte(server)),
	}
}

type AuthInfo struct {
	LoginDomain string `json:"loginDomain"`
	AuthType    string `json:"authType"`
	AuthName    string `json:"authName"`
	LoginURL    string `json:"loginUrl"`
}

type LoginResult struct{ Username, SID string }

type Credentials struct {
	AuthType, Domain, Username, Password, Phone string
	Saved                                       *SavedSession
}

func traceID() string {
	return fmt.Sprintf("%08x", mathrand.Uint32())
}

func (s *Session) withGraphCheckCode(process func(string) (int, error)) error {
	graphCheckCodeEnable, err := process("")
	if err != nil {
		return err
	}

	for attempt := 1; graphCheckCodeEnable == 1 && attempt <= maxAttempts; attempt++ {
		imgData, err := s.checkCode()
		if err != nil {
			return err
		}

		_, _, err = s.authConfig(false, true)
		if err != nil {
			return err
		}

		graphCheckCode, err := s.Captcha(imgData)
		if err != nil {
			return err
		}
		graphCheckCodeEnable, err = process(graphCheckCode)
		if err != nil {
			return err
		}

		if graphCheckCodeEnable == 0 {
			return nil
		}
	}

	if graphCheckCodeEnable != 0 {
		return fmt.Errorf("captcha verification failed after %d attempts", maxAttempts)
	}
	return nil
}

func (s *Session) GetAuthInfoList() ([]AuthInfo, error) {
	_, list, err := s.authConfig(false, true)
	return list, err
}

func (s *Session) continueAuth(step authStep) error {
	for attempt := 0; attempt < maxAuthSteps; attempt++ {
		var err error
		switch step.Service {
		case "":
			return nil
		case "auth/authCheck", "auth/accessCheck":
			step, err = s.next(step.Service, nil, nil)
		case "auth/sms":
			step, err = s.completeSMS(step)
		case "auth/customSms":
			step, err = s.completeCustomSMS()
		case "auth/totp":
			step, err = s.completeTOTP()
		case "auth/radius":
			step, err = s.completeRadius("auth/token")
		case "auth/challenge":
			step, err = s.completeRadius("auth/challenge")

		case "auth/preEnhancedAuth", "auth/enhancedConfirm", "auth/enhancedDone", "auth/bindAuthDevice":
			step, err = s.completeEnhancedAuth(step)
		case "auth/token":
			return fmt.Errorf("token authentication type is missing")
		default:
			return fmt.Errorf("unsupported next authentication service: %s", step.Service)
		}
		if err != nil {
			return err
		}
	}
	if step.Service == "" {
		return nil
	}
	return fmt.Errorf("authentication chain exceeded %d steps", maxAuthSteps)
}

func (s *Session) Login(method Credentials, deviceID string) (LoginResult, error) {
	s.deviceID = deviceID
	s.env = base64.StdEncoding.EncodeToString([]byte(`{"deviceId":"` + deviceID + `"}`))

	restored := s.restore(method)
	isLogin, authInfoList, err := s.authConfig(false, true)
	if restored && (err == errSessionRejected || (err == nil && isLogin != 1)) {
		// The gateway revoked the saved session. Start a clean browser flow.
		s.resetPortal()
		isLogin, authInfoList, err = s.authConfig(false, true)
	}
	if err != nil {
		return LoginResult{}, err
	}
	if isLogin != 1 {
		var foundAuthInfo *AuthInfo
		for _, authInfo := range authInfoList {
			if authInfo.AuthType == method.AuthType && authInfo.LoginDomain == method.Domain {
				foundAuthInfo = &authInfo
				break
			}
		}
		if foundAuthInfo == nil {
			return LoginResult{}, fmt.Errorf("auth type/login domain combination not found: auth type: %s, login domain: %s", method.AuthType, method.Domain)
		}

		switch method.AuthType {
		case "auth/cas", "auth/httpsOauth2":
			err = s.browserLogin(*foundAuthInfo)
		case "auth/psw":
			err = s.withGraphCheckCode(func(code string) (int, error) {
				return s.pswImpl(method.Username, method.Password, method.Domain, code)
			})
		case "auth/smsCheckCode":
			err = s.loginAuthSmsCheckCode(method.Phone, method.Domain)
			s.username = smsUsername(method.Phone, method.Domain)
		default:
			return LoginResult{}, fmt.Errorf("unsupported authentication method")
		}
		if err != nil {
			return LoginResult{}, err
		}

		err = s.reportEnv()
		if err != nil {
			return LoginResult{}, err
		}

		err = s.continueAuth(authStep{Service: "auth/authCheck"})
		if err != nil {
			return LoginResult{}, err
		}
	}
	username, err := s.onlineInfo()
	if err != nil {
		return LoginResult{}, err
	}

	for _, cookie := range s.client.Jar.Cookies(&url.URL{Host: s.baseHost, Scheme: "https"}) {
		if cookie.Name == "sid" && cookie.Value != "" {
			return LoginResult{Username: username, SID: cookie.Value}, nil
		}
	}
	return LoginResult{}, fmt.Errorf("missing aTrust session cookie")
}

func (s *Session) Close() { s.client.CloseIdleConnections() }
