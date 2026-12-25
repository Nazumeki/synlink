package auth

import (
	"fmt"
	"net/url"
)

type authServiceInfo struct {
	AuthID   string `json:"authId"`
	AuthType string `json:"authType"`
	SubType  string `json:"subType"`
}

type authStepData struct {
	NextService     string            `json:"nextService"`
	NextServiceList []authServiceInfo `json:"nextServiceList"`
}

type authStep struct {
	Service string
	AuthID  string
}

func authStepFromData(data authStepData) authStep {
	step := authStep{Service: data.NextService}

	var selected *authServiceInfo
	for i := range data.NextServiceList {
		service := &data.NextServiceList[i]
		if step.Service != "" && service.AuthType == step.Service {
			selected = service
			break
		}
	}
	if selected == nil && len(data.NextServiceList) > 0 {
		selected = &data.NextServiceList[0]
	}

	if selected != nil {
		step.AuthID = selected.AuthID
		switch step.Service {
		case "":
			step.Service = selected.AuthType
		case "auth/token":
			switch selected.AuthType {
			case "auth/totp", "auth/radius", "auth/challenge":
				step.Service = selected.AuthType
			case "auth/token":
				if selected.SubType == "totp" {
					step.Service = "auth/totp"
				}
			}
		}
	}

	if step.Service == "auth/sendSms" {
		step.Service = "auth/sms"
	}

	// Some older gateways omit authType and only return an authId. This was
	// historically the response shape for SMS secondary authentication.
	if step.Service == "" && step.AuthID != "" {
		step.Service = "auth/sms"
	}

	return step
}

func (s *Session) next(service string, query url.Values, payload any) (authStep, error) {
	var reply struct {
		Code    *int
		Message string
		Data    authStepData
	}
	if err := s.request("/passport/v1/"+service, query, payload, &reply); err != nil {
		return authStep{}, err
	}
	if reply.Code == nil {
		return authStep{}, fmt.Errorf("%s response missing status code", service)
	}
	if *reply.Code != 0 {
		return authStep{}, fmt.Errorf("%s failed with code %d: %s", service, *reply.Code, reply.Message)
	}
	return authStepFromData(reply.Data), nil
}

func (s *Session) completeTOTP() (authStep, error) {
	token, err := s.Prompt("Please enter the TOTP token: ")
	if err != nil {
		return authStep{}, err
	}
	payload := map[string]any{
		"action":            "auth",
		"totpToken":         token,
		"isPrevEffect":      false,
		"skipSecondaryAuth": 0,
	}
	s.addUsername(payload)
	return s.next("auth/token", nil, payload)
}

func (s *Session) completeRadius(service string) (authStep, error) {
	token, err := s.Prompt("Please enter the RADIUS token: ")
	if err != nil {
		return authStep{}, err
	}

	payload := map[string]any{
		"radiusToken":       token,
		"skipSecondaryAuth": 0,
	}
	s.addUsername(payload)
	return s.next(service, nil, payload)
}

func (s *Session) addUsername(payload map[string]any) {
	if s.username != "" {
		payload["username"] = s.username
	}
}

func (s *Session) completeEnhancedAuth(step authStep) (authStep, error) {
	params := url.Values{}
	if step.AuthID != "" {
		params.Set("authId", step.AuthID)
	}
	switch step.Service {
	case "auth/preEnhancedAuth", "auth/enhancedConfirm", "auth/enhancedDone":
		return s.next(step.Service, params, nil)
	case "auth/bindAuthDevice":
		payload := map[string]string{"deviceId": s.deviceID}
		if step.AuthID != "" {
			payload["authId"] = step.AuthID
		}
		return s.next(step.Service, params, payload)
	default:
		return authStep{}, fmt.Errorf("unsupported enhanced authentication service: %s", step.Service)
	}
}
