package auth

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Normal session endpoints use GET without a payload and POST for forms or JSON.
func (s *Session) request(path string, query url.Values, payload, result any) error {
	method := http.MethodGet
	var body io.Reader
	var contentType string
	switch value := payload.(type) {
	case nil:
	case url.Values:
		method = http.MethodPost
		contentType = "application/x-www-form-urlencoded"
		body = strings.NewReader(value.Encode())
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		method = http.MethodPost
		contentType = "application/json;charset=utf-8"
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(s.ctx, method, s.baseURL+path+"?"+sharedParams(query).Encode(), body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("x-csrf-token", s.csrfToken)
	req.Header.Set("x-sdp-traceid", traceID())
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	switch path {
	case "/passport/v1/auth/token", "/passport/v1/auth/challenge", "/passport/v1/auth/psw",
		"/passport/v1/public/sendSms", "/passport/v1/auth/smsCheckCode", "/passport/v1/auth/preEnhancedAuth",
		"/passport/v1/auth/enhancedConfirm", "/passport/v1/auth/enhancedDone", "/passport/v1/auth/bindAuthDevice":
		req.Header.Set("x-sdp-env", s.env)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP status %d", path, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, result)
}

func (s *Session) ServerVersionInfo() (ServerVersionInfo, error) {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, s.baseURL+"/public/manifest", nil)
	if err != nil {
		return ServerVersionInfo{}, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return ServerVersionInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ServerVersionInfo{}, fmt.Errorf("aTrust server manifest returned HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ServerVersionInfo{}, err
	}
	return ParseServerVersionInfo(body)
}

var errSessionRejected = errors.New("gateway rejected the session")

func (s *Session) authConfig(mod, needTicket bool) (int, []AuthInfo, error) {
	params := sharedParams(nil)
	if mod {
		params.Set("mod", "1")
	}
	if needTicket {
		params.Set("needTicket", "1")
	}

	u := s.baseURL + "/passport/v1/public/authConfig"
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, u+"?"+params.Encode(), nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("x-csrf-token", s.csrfToken)

	req.Header.Set("x-sdp-rid", s.rid)
	req.Header.Set("x-sdp-traceid", traceID())

	resp, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}

	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return 0, nil, errSessionRejected
	}
	if resp.StatusCode != http.StatusOK {
		return 0, nil, fmt.Errorf("authConfig returned HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}

	var re struct {
		Code int
		Data struct {
			AuthServerInfoList []AuthInfo `json:"authServerInfoList"`
			IsLogin            int        `json:"isLogin"`
			CSRF               string     `json:"csrfToken"`
			Security           struct {
				CSRF string `json:"csrfToken"`
			} `json:"security"`
			PubKey         string             `json:"pubKey"`
			PubKeyExp      string             `json:"pubKeyExp"`
			AntiReplayRand string             `json:"antiReplayRand"`
			AntiMITM       antiMITMAttackData `json:"antiMITMAttackData"`
		} `json:"data"`
	}
	err = json.Unmarshal(body, &re)
	if err != nil {
		return 0, nil, err
	}
	if re.Code != 0 {
		return 0, nil, fmt.Errorf("authConfig failed with code %d", re.Code)
	}
	responseCSRFToken := re.Data.CSRF
	if responseCSRFToken == "" {
		responseCSRFToken = re.Data.Security.CSRF
	}
	if re.Data.AntiMITM.Enable == 1 || re.Data.AntiMITM.MITMSignature != "" {
		if err := s.checkAntiMITMAuthConfig(resp, re.Data.AntiMITM, responseCSRFToken); err != nil {
			return 0, nil, fmt.Errorf("aTrust server verification failed: %w", err)
		}
	}

	s.csrfToken = responseCSRFToken
	s.pubKey = re.Data.PubKey
	s.pubKeyExp = re.Data.PubKeyExp
	s.antiReplayRand = re.Data.AntiReplayRand

	return re.Data.IsLogin, re.Data.AuthServerInfoList, nil
}

func (s *Session) checkAntiMITMAuthConfig(resp *http.Response, data antiMITMAttackData, csrfToken string) error {
	if err := verifySangforChallenge(data); err != nil {
		return err
	}
	if err := verifySangforMITMSignature(data); err != nil {
		return err
	}
	if data.Enable != 1 {
		return nil
	}
	if resp.TLS == nil {
		return fmt.Errorf("aTrust anti-MITM verification failed: response was not received over TLS")
	}
	if err := verifySangforCertificateIdentity(resp.TLS.PeerCertificates, data); err != nil {
		return err
	}
	if data.AntiMITMRequest {
		return nil
	}
	return s.performAntiMITMRequest(data, csrfToken)
}

func (s *Session) performAntiMITMRequest(data antiMITMAttackData, csrfToken string) error {
	nonce, err := sangforNonce()
	if err != nil {
		return fmt.Errorf("aTrust anti-MITM request failed: generate nonce: %w", err)
	}
	payload := []byte(fmt.Sprintf("\n            {\n                \"nonce\": \"%s\",\n                \"ticket\": \"%s\"\n            }\n        ", nonce, data.Ticket))

	params := sharedParams(nil)
	if s.deviceID != "" {
		params.Set("mobileId", s.deviceID)
	}
	u := s.baseURL + "/controller/v1/public/antiMITMRequest"
	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, u+"?"+params.Encode(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-csrf-token", csrfToken)
	req.Header.Set("x-sdp-rid", s.rid)
	req.Header.Set("x-sdp-traceid", traceID())

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("aTrust anti-MITM request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("aTrust anti-MITM request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("aTrust anti-MITM request failed with HTTP status %d", resp.StatusCode)
	}

	var result struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Nonce          string `json:"nonce"`
			AntiMITMEnable int    `json:"antiMITMEnable"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("aTrust anti-MITM request failed: invalid response: %w", err)
	}
	if result.Data.Nonce != nonce {
		return fmt.Errorf("aTrust anti-MITM request nonce mismatch")
	}
	if result.Code == 10000004 {
		return fmt.Errorf("aTrust anti-MITM request denied: session not found")
	}
	if result.Code == 10000008 {
		return fmt.Errorf("aTrust anti-MITM request detected a MITM attack")
	}

	expected := sangforHMAC(sangforSignatureKey(data), body)
	actual := strings.ToUpper(resp.Header.Get("X-Response-Sig"))
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
		return fmt.Errorf("aTrust anti-MITM response signature mismatch")
	}
	return nil
}

func (s *Session) reportEnv() error {
	u := "/controller/v1/public/reportEnv"

	if s.ticket == "" {
		return fmt.Errorf("ticket is empty")
	}

	payload := map[string]interface{}{
		"ticket":   s.ticket,
		"deviceId": s.deviceID,
		"env": map[string]interface{}{
			"endpoint": map[string]interface{}{
				"device_id": s.deviceID,
				"device": map[string]interface{}{
					"type": "browser",
				},
			},
		},
	}
	var re struct{ Code int }
	if err := s.request(u, nil, payload, &re); err != nil {
		return err
	}

	if re.Code != 0 {
		return fmt.Errorf("reportEnv failed with code %d", re.Code)
	}

	return nil
}

func (s *Session) onlineInfo() (string, error) {
	var re struct {
		Code int
		Data struct{ Username string }
	}
	if err := s.request("/passport/v1/user/onlineInfo", nil, nil, &re); err != nil {
		return "", err
	}
	if re.Code != 0 {
		return "", fmt.Errorf("onlineInfo failed with code %d", re.Code)
	}

	return re.Data.Username, nil
}

func (s *Session) ClientResource() ([]byte, error) {
	u := "/controller/v1/user/clientResource"
	payload := map[string]interface{}{
		"resourceType": map[string]interface{}{
			"sdpPolicy":       struct{}{},
			"appList":         struct{}{},
			"favoriteAppList": struct{}{},
			"featureCenter":   struct{}{},
			"uemSpace": map[string]interface{}{
				"params": map[string]string{"action": "login"},
			},
		},
	}
	var raw json.RawMessage
	err := s.request(u, nil, payload, &raw)
	return raw, err
}

func (s *Session) checkCode() ([]byte, error) {
	u := s.baseURL + "/passport/v1/public/checkCode"
	params := sharedParams(url.Values{
		"rnd": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
	})
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, u+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "image/webp,image/apng,image/*,*/*;q=0.8")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("checkCode returned HTTP status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func parsePortalTicketFromRedirect(redirectLocation, baseHost string) (string, error) {
	redirectURL, err := url.Parse(redirectLocation)
	if err != nil || !portalURL(redirectURL, baseHost, "/portal/shortcut.html") {
		return "", errors.New("invalid portal redirect")
	}
	queries, err := url.ParseQuery(redirectURL.RawQuery)
	if err != nil || len(queries["data"]) != 1 || queries.Get("data") == "" {
		return "", errors.New("invalid portal redirect data")
	}

	var tk struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal([]byte(queries.Get("data")), &tk); err != nil {
		return "", err
	}
	if tk.Ticket == "" {
		return "", fmt.Errorf("invalid portal data: ticket not found")
	}
	return tk.Ticket, nil
}
