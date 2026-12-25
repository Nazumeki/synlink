package auth

import (
	"fmt"
	"net/url"
)

const smsPrompt = "Please enter the SMS verification code: "

func smsUsername(phone, domain string) string { return phone + "@" + domain }

func (s *Session) loginAuthSmsCheckCode(phone, domain string) error {
	user := smsUsername(phone, domain)
	if err := s.withGraphCheckCode(func(captcha string) (int, error) {
		return s.submitLogin("public/sendSms", map[string]string{"phone": user, "graphCheckCode": captcha})
	}); err != nil {
		return err
	}
	code, err := s.Prompt(smsPrompt)
	if err != nil {
		return err
	}
	return s.withGraphCheckCode(func(captcha string) (int, error) {
		payload := map[string]string{"code": code, "phone": user}
		if captcha != "" {
			payload["graphCheckCode"] = captcha
		}
		return s.submitLogin("auth/smsCheckCode", payload)
	})
}

func (s *Session) completeCustomSMS() (authStep, error) {
	_, err := s.next("auth/customSms", url.Values{"action": {"sendcustomsms"}}, map[string]string{"isPrevEffect": "0", "taskId": ""})
	if err != nil {
		return authStep{}, err
	}
	code, err := s.Prompt(smsPrompt)
	if err != nil {
		return authStep{}, err
	}
	return s.next("auth/customSms", url.Values{"action": {"checkcustomcode"}}, map[string]any{
		"isPrevEffect": false, "customCode": code, "skipSecondaryAuth": "0", "taskId": "",
	})
}

func (s *Session) completeSMS(step authStep) (authStep, error) {
	params := url.Values{"action": {"sendsms"}}
	phoneQuery := url.Values{}
	// Gateways with an authId refresh the ticket before sending. Stateful
	// gateways refresh it between sending and checking the code.
	if step.AuthID != "" {
		if _, _, err := s.authConfig(true, true); err != nil {
			return authStep{}, err
		}
		phoneQuery.Set("authId", step.AuthID)
		params.Set("authId", step.AuthID)
		params.Set("isPrevEffect", "0")
		params.Set("taskId", "")
	}
	// The phone lookup initializes some sessions. Gateways can omit this endpoint.
	_ = s.request("/passport/v1/public/phoneNumber", phoneQuery, nil, &struct{}{})
	var result struct {
		Code    *int
		Message string
	}
	if err := s.request("/passport/v1/auth/sms", params, nil, &result); err != nil {
		return authStep{}, err
	}
	if result.Code == nil || (*result.Code != 0 && *result.Code != 75500401) {
		return authStep{}, fmt.Errorf("SMS request failed: %s", result.Message)
	}
	if step.AuthID == "" {
		if _, _, err := s.authConfig(true, true); err != nil {
			return authStep{}, err
		}
	}
	code, err := s.Prompt(smsPrompt)
	if err != nil {
		return authStep{}, err
	}
	query := url.Values{"action": {"checkcode"}}
	if step.AuthID == "" {
		return s.next("auth/sms", query, url.Values{"code": {code}, "skipSecondaryAuth": {"0"}})
	}
	return s.next("auth/sms", query, map[string]any{"isPrevEffect": false, "code": code, "skipSecondaryAuth": "0", "taskId": "", "authId": step.AuthID})
}
