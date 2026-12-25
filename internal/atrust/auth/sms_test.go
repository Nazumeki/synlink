package auth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecondarySMSFlows(t *testing.T) {
	for _, tc := range []struct {
		name  string
		step  authStep
		order string
	}{
		{"form", authStep{Service: "auth/sms"}, "phone send config check"},
		{"json", authStep{Service: "auth/sms", AuthID: "challenge"}, "config phone send check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan string, 8)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if q.Get("clientType") != "SDPClient" || r.Header.Get("x-sdp-traceid") == "" {
					t.Error("missing shared request metadata")
				}
				switch r.URL.Path {
				case "/passport/v1/public/authConfig":
					calls <- "config"
					if q.Get("mod") != "1" || q.Get("needTicket") != "1" {
						t.Error("ticket refresh missing")
					}
					fmt.Fprint(w, `{"data":{"csrfToken":"new"}}`)
				case "/passport/v1/public/phoneNumber":
					calls <- "phone"
					if q.Get("authId") != tc.step.AuthID {
						t.Error("wrong phone lookup")
					}
					fmt.Fprint(w, `{"code":0}`)
				case "/passport/v1/auth/sms":
					switch q.Get("action") {
					case "sendsms":
						calls <- "send"
						if r.Method != "GET" || q.Get("authId") != tc.step.AuthID {
							t.Error("wrong SMS request")
						}
						fmt.Fprint(w, `{"code":75500401}`)
					case "checkcode":
						calls <- "check"
						if r.Method != "POST" || r.Header.Get("x-csrf-token") != "new" {
							t.Error("SMS check missing refreshed token")
						}
						if tc.step.AuthID == "" {
							if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.FormValue("code") != "123456" || r.FormValue("skipSecondaryAuth") != "0" {
								t.Error("bad form payload")
							}
						} else {
							var p struct{ AuthID, Code, SkipSecondaryAuth string }
							if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(r.Body).Decode(&p) != nil || p.AuthID != "challenge" || p.Code != "123456" || p.SkipSecondaryAuth != "0" {
								t.Error("bad JSON payload")
							}
						}
						fmt.Fprint(w, `{"code":0,"data":{"nextService":"auth/totp"}}`)
					default:
						http.Error(w, "unknown action", 400)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			s := newTLSTestSession(server)
			s.Prompt = func(string) (string, error) { return "123456", nil }
			next, err := s.completeSMS(tc.step)
			if err != nil || next.Service != "auth/totp" {
				t.Fatalf("next=%+v err=%v", next, err)
			}

			var got []string
			for len(calls) > 0 {
				got = append(got, <-calls)
			}
			if strings.Join(got, " ") != tc.order {
				t.Fatalf("requests %v, want %s", got, tc.order)
			}
		})
	}
}

func TestPrimarySMSLoginWithTokenAndCaptcha(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		if r.Method == "POST" {
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
			}
		}
		switch r.URL.Path {
		case "/passport/v1/public/authConfig":
			fmt.Fprint(w, `{"data":{"csrfToken":"test","authServerInfoList":[{"authType":"auth/smsCheckCode","loginDomain":"campus"}]}}`)
		case "/passport/v1/public/sendSms":
			if p["phone"] != "123@campus" || r.Header.Get("x-sdp-env") == "" {
				t.Error("wrong SMS identity")
			}
			if p["graphCheckCode"] != "solved" {
				fmt.Fprint(w, `{"code":401,"data":{"graphCheckCodeEnable":1}}`)
				return
			}
			fmt.Fprint(w, `{"code":0}`)
		case "/passport/v1/public/checkCode":
			fmt.Fprint(w, "image")
		case "/passport/v1/auth/smsCheckCode":
			if p["code"] != "sms" {
				t.Error("wrong SMS code")
			}
			fmt.Fprint(w, `{"code":0,"data":{"ticket":"accepted"}}`)
		case "/controller/v1/public/reportEnv":
			if p["ticket"] != "accepted" {
				t.Error("wrong ticket")
			}
			fmt.Fprint(w, `{"code":0}`)
		case "/passport/v1/auth/authCheck":
			fmt.Fprint(w, `{"code":0,"data":{"nextService":"auth/totp"}}`)
		case "/passport/v1/auth/token":
			if p["username"] != "123@campus" || p["totpToken"] != "token" {
				t.Error("wrong secondary identity")
			}
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "session", Path: "/"})
			fmt.Fprint(w, `{"code":0}`)
		case "/passport/v1/user/onlineInfo":
			fmt.Fprint(w, `{"code":0,"data":{"username":"student"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	s := newTLSTestSession(server)
	prompts := 0
	s.Prompt = func(string) (string, error) {
		prompts++
		if prompts == 1 {
			return "sms", nil
		}
		return "token", nil
	}
	s.Captcha = func(image []byte) (string, error) {
		if string(image) != "image" {
			t.Fatal("wrong captcha")
		}
		return "solved", nil
	}
	result, err := s.Login(Credentials{AuthType: "auth/smsCheckCode", Domain: "campus", Phone: "123"}, "device")
	if err != nil || result.Username != "student" || result.SID != "session" || prompts != 2 {
		t.Fatalf("failed SMS login, prompts %d, error %v", prompts, err)
	}
}

func TestAuthStepRejectsInvalidResponse(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{{502, `{"code":0}`}, {200, `{}`}, {200, `{"code":401}`}, {200, `{"code":0}trailing`}} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) }))
		_, err := newTLSTestSession(server).next("auth/authCheck", nil, nil)
		server.Close()
		if err == nil {
			t.Errorf("accepted %v", tc)
		}
	}
}
