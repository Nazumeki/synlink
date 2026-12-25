package easyconnect

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	utls "github.com/refraction-networking/utls"
)

var ErrCertRequired = errors.New("cert required")
var errNotFound = errors.New("not found")

// request keeps the session cookie on the selected gateway and closes the
// response before waiting for interactive input.
func (c *Client) request(method, path string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(c.lifecycleCtx, method, "https://"+c.server+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	if c.twfID != "" {
		req.Header.Set("Cookie", "TWFID="+c.twfID)
		req.Header.Set("User-Agent", "EasyConnect_windows")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("EasyConnect returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) requestTwfID() error {
	body, err := c.request(http.MethodGet, "/por/login_auth.csp?apiversion=1", nil)
	if err != nil {
		return err
	}
	var challenge struct {
		ID    string `xml:"TwfID"`
		Key   string `xml:"RSA_ENCRYPT_KEY"`
		Exp   int    `xml:"RSA_ENCRYPT_EXP"`
		CSRF  string `xml:"CSRF_RAND_CODE"`
		Image string `xml:"RndImg"`
	}
	challenge.Exp = 65537
	if err := xml.Unmarshal(body, &challenge); err != nil {
		return errors.New("invalid EasyConnect login response")
	}
	modulus, ok := new(big.Int).SetString(challenge.Key, 16)
	if !ok || challenge.ID == "" || challenge.Exp <= 0 {
		return errors.New("incomplete EasyConnect login response")
	}
	c.twfID = challenge.ID
	pubKey := rsa.PublicKey{N: modulus, E: challenge.Exp}
	csrfCode := challenge.CSRF
	password := c.password
	if csrfCode != "" {
		password += "_" + csrfCode
	}
	encryptedPassword, err := rsa.EncryptPKCS1v15(rand.Reader, &pubKey, []byte(password))
	if err != nil {
		return err
	}
	encryptedPasswordHex := hex.EncodeToString(encryptedPassword)

	var randCode string
	if challenge.Image == "1" {
		image, err := c.request(http.MethodGet, "/por/rand_code.csp?apiversion=1", nil)
		if err != nil {
			return err
		}
		randCode, err = c.captcha(image)
		if err != nil {
			return err
		}
	}

	form := url.Values{
		"svpn_rand_code":    {randCode},
		"mitm":              {""},
		"svpn_req_randcode": {csrfCode},
		"svpn_name":         {c.username},
		"svpn_password":     {encryptedPasswordHex},
	}

	body, err = c.request(http.MethodPost, "/por/login_psw.csp?anti_replay=1&encrypt=1&type=cs", form)
	if err != nil {
		return err
	}
	var reply struct{ NextAuth, NextService, Result, TwfID string }
	if err := xml.Unmarshal(body, &reply); err != nil {
		return errors.New("invalid EasyConnect password response")
	}
	if reply.TwfID != "" {
		c.twfID = reply.TwfID
	}
	switch {
	case reply.NextService == "auth/sms" || reply.NextAuth == "2":
		return c.verifyCode(true)
	case reply.NextService == "auth/token" || reply.NextAuth == "7":
		return c.verifyCode(false)
	case reply.NextAuth == "0":
		return ErrCertRequired
	case reply.NextAuth != "" && reply.NextAuth != "-1":
		return errors.New("unsupported EasyConnect authentication method")
	case reply.Result != "1":
		return errors.New("EasyConnect sign-in failed")
	}
	return nil
}

func (c *Client) verifyCode(sms bool) error {
	label, path, field := "TOTP", "/por/login_token.csp", "svpn_inputtoken"
	if sms {
		body, err := c.request(http.MethodPost, "/por/login_sms.csp?apiversion=1", nil)
		if err != nil {
			return err
		}
		reply := string(body)
		if !strings.Contains(reply, "验证码已发送到您的手机") && !strings.Contains(reply, "请输入验证码：") && !strings.Contains(reply, "<USER_PHONE>") {
			return errors.New("unexpected SMS response")
		}
		label, path, field = "SMS", "/por/login_sms1.csp?apiversion=1", "svpn_inputsms"
	}
	code, err := c.prompt(fmt.Sprintf("Please enter your %s code: ", label))
	if err != nil {
		return err
	}
	body, err := c.request(http.MethodPost, path, url.Values{field: {code}})
	if err != nil {
		return err
	}
	reply := string(body)
	if sms {
		if !strings.Contains(reply, "Auth sms suc") && !strings.Contains(reply, "欢迎访问") {
			return errors.New("SMS verification failed")
		}
	} else if !strings.Contains(reply, "Totp auth succ") {
		return errors.New("TOTP verification failed")
	}
	match := regexp.MustCompile(`<TwfID>([^<]+)</TwfID>`).FindSubmatch(body)
	if match != nil {
		c.twfID = string(match[1])
	} else if !sms {
		return errors.New("missing session after TOTP")
	}
	return nil
}

// requestUpdateSession pings /por/update_session.csp to keep the server-side
// session alive. The official EasyConnect client calls this periodically;
// without it, sangfor servers with strict idle policies (e.g. HUST) close
// the session, which the tunnel layer surfaces as a "broken pipe" →
// "unexpected handshake reply" kick cascade.
func (c *Client) requestUpdateSession(ctx context.Context) error {
	u := url.URL{
		Scheme: "https",
		Host:   c.server,
		Path:   "/por/update_session.csp",
	}
	q := url.Values{}
	q.Set("twfid", c.twfID)
	q.Set("apiversion", "1")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", "TWFID="+c.twfID)
	req.Header.Set("User-Agent", "EasyConnect_Linux_Ubuntu")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return errNotFound
		}
		return fmt.Errorf("update_session: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	// Successful body looks like:
	//   <Auth><Message>success</Message><ErrorCode>1</ErrorCode><TwfID>...</TwfID></Auth>
	var reply struct {
		Message   string `xml:"Message"`
		ErrorCode string `xml:"ErrorCode"`
	}
	if err := xml.Unmarshal(body, &reply); err != nil {
		return fmt.Errorf("update_session: parse reply: %w", err)
	}
	if reply.Message != "success" || reply.ErrorCode != "1" {
		return fmt.Errorf("update_session: unexpected reply message=%q error_code=%q", reply.Message, reply.ErrorCode)
	}
	return nil
}

func (c *Client) requestToken() error {
	ctx, cancel := c.rawRequestContext()
	defer cancel()
	dialConn, err := c.underlayDialer.DialContext(ctx, "tcp", c.server)
	if err != nil {
		return err
	}
	defer dialConn.Close()
	conn := utls.UClient(dialConn, &utls.Config{
		ServerName: c.hostname(),
	}, utls.HelloGolang)
	defer func(conn *utls.UConn) {
		_ = conn.Close()
	}(conn)
	clearDeadline, err := armConnectionContext(ctx, conn)
	if err != nil {
		return err
	}
	defer clearDeadline()
	if err := conn.HandshakeContext(ctx); err != nil {
		return err
	}

	// When establish an HTTPS connection to server and send a valid request with TWFID to it
	// The **TLS ServerHello SessionId** is the first part of token
	_, err = io.WriteString(
		conn,
		"GET /por/conf.csp HTTP/1.1\r\nHost: "+c.server+
			"\r\nCookie: TWFID="+c.twfID+
			"\r\n\r\nGET /por/rclist.csp HTTP/1.1\r\nHost: "+c.server+
			"\r\nCookie: TWFID="+c.twfID+"\r\n\r\n",
	)
	if err != nil {
		return err
	}

	sessionID := hex.EncodeToString(conn.HandshakeState.ServerHello.SessionId)

	buf := make([]byte, 8)
	n, err := conn.Read(buf)
	if n == 0 || err != nil {
		return fmt.Errorf("ECAgent request invalid: read %d bytes: %w", n, err)
	}

	if len(sessionID) < 31 || len(c.twfID) < 16 {
		return errors.New("invalid EasyConnect session identifiers")
	}
	c.token = (*[48]byte)([]byte(sessionID[:31] + "\x00" + c.twfID))

	return nil
}

func (c *Client) requestIP() error {
	ctx, cancel := c.rawRequestContext()
	defer cancel()
	conn, err := c.tlsConn(ctx)
	if err != nil {
		return err
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_ = conn.Close()
		}
	}()
	clearDeadline, err := armConnectionContext(ctx, conn)
	if err != nil {
		return err
	}
	defer clearDeadline()

	// Request IP Packet
	message := []byte{0x00, 0x00, 0x00, 0x00}
	message = append(message, c.token[:]...)
	message = append(message, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff}...)

	n, err := conn.Write(message)
	if err != nil {
		return err
	}

	reply := make([]byte, 0x80)
	n, err = conn.Read(reply)
	if err != nil {
		return err
	}

	if n < 8 || reply[0] != 0x00 {
		return errors.New("unexpected request IP reply")
	}

	c.ip = reply[4:8]
	c.ipReverse = []byte{c.ip[3], c.ip[2], c.ip[1], c.ip[0]}

	// Request IP conn CAN NOT be closed, otherwise tx/rx handshake will fail
	c.setRequestIPConn(conn)
	succeeded = true

	return nil
}

func (c *Client) setRequestIPConn(conn net.Conn) {
	c.requestIPConnMu.Lock()
	if c.requestIPConn != nil {
		_ = c.requestIPConn.Close()
	}
	c.requestIPConn = conn
	c.requestIPConnMu.Unlock()
}
