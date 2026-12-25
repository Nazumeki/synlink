package atrust

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestReadIPTunnelResponses(t *testing.T) {
	auth := []byte(`{"code":0,"message":"OK"}`)
	response := []byte{0x05, 0xD0, 0x53, 0x00, byte(len(auth) >> 8), byte(len(auth))}
	response = append(response, auth...)
	response = append(response, 0x05, 0x00, 0x7F, 0x01, 10, 249, 8, 102, 0x00, 0x00)

	ips, err := readIPTunnelResponses(bytes.NewReader(response), true)
	if err != nil {
		t.Fatalf("readIPTunnelResponses() error = %v", err)
	}
	if got := ips[0].String(); got != "10.249.8.102" {
		t.Fatalf("VIP = %s, want 10.249.8.102", got)
	}
}

func TestReadIPTunnelResponsesRejectsAuthStatusWithoutLosingFraming(t *testing.T) {
	auth := []byte(`{"code":1,"message":"denied"}`)
	response := []byte{0x05, 0xD0, 0x53, 0x81, byte(len(auth) >> 8), byte(len(auth))}
	response = append(response, auth...)
	reader := bytes.NewReader(response)

	_, err := readIPTunnelResponses(reader, true)
	if err == nil || !strings.Contains(err.Error(), "status 129") {
		t.Fatalf("readIPTunnelResponses() error = %v", err)
	}
	if reader.Len() != 0 {
		t.Fatalf("unread auth response bytes = %d", reader.Len())
	}
}

func TestIPVIPResponseIgnoresThirdHeaderByte(t *testing.T) {
	size, err := parseInitialVIPHeader([]byte{5, 0, 0x01, 0x01})
	if err != nil || size != 6 {
		t.Fatalf("VIP header size %d, error %v", size, err)
	}
}

func TestReadDualStackTunnelReply(t *testing.T) {
	reply := []byte{5, 0xd0, 0x53, 0, 0, 0, 5, 0, 0, 5, 192, 0, 2, 1}
	reply = append(reply, net.ParseIP("2001:db8::1")...)
	reply = append(reply, 0, 0)
	if _, err := readIPTunnelResponses(bytes.NewReader(reply), true); err == nil {
		t.Fatal("accepted empty initial auth response")
	}
	ips, err := readIPTunnelResponses(bytes.NewReader(reply), false)
	if err != nil || len(ips) != 2 || ips[0].String() != "192.0.2.1" || ips[1].String() != "2001:db8::1" {
		t.Fatalf("ips %v err %v", ips, err)
	}
}

func TestIPAuthRequestUsesEncodedJSONLength(t *testing.T) {
	payload, err := json.Marshal(authRequestSID{Sid: `sid-with-"-quote`})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	request := wrapAuthReqData(payload, 1)
	if got := int(binary.BigEndian.Uint16(request[5:7])); got != len(payload) {
		t.Fatalf("auth payload length = %d, want %d", got, len(payload))
	}
	if got := request[7 : 7+len(payload)]; string(got) != string(payload) {
		t.Fatalf("auth payload = %q, want %q", got, payload)
	}
	if got := request[7+len(payload):]; string(got) != string([]byte{0x05, 0x04, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}) {
		t.Fatalf("VIP request = % X", got)
	}
}

func TestParseIPAuthResponseUsesResponseCode(t *testing.T) {
	tests := []struct {
		name       string
		response   string
		wantErrMsg string
	}{
		{name: "success without OK message", response: `{"code":0,"message":"Successful"}`},
		{name: "failed response containing OK", response: `{"code":73600007,"message":"NOT OK"}`, wantErrMsg: "code 73600007"},
		{name: "malformed response", response: `{"code":`, wantErrMsg: "failed to parse"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := parseIPAuthResponse([]byte(test.response))
			if test.wantErrMsg == "" {
				if err != nil {
					t.Fatalf("parseIPAuthResponse() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErrMsg) {
				t.Fatalf("parseIPAuthResponse() error = %v, want message %q", err, test.wantErrMsg)
			}
		})
	}
}
