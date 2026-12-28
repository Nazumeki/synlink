package easyconnect

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMalformedGateway(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/por/login_auth.csp" {
			t.Error("continued login after malformed response")
		}
		io.WriteString(w, "<Auth><TwfID>secret</TwfID></Auth>")
	}))
	defer server.Close()
	c := NewClient(t.Context(), Options{Server: strings.TrimPrefix(server.URL, "https://"), UnderlayDialer: &net.Dialer{}})
	defer c.Close()
	c.httpClient = server.Client()
	if err := c.Setup(); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("bad login error: %v", err)
	}
	if err := c.parseResources([]byte("<html/>")); err == nil {
		t.Fatal("accepted non-resource")
	}
}

func TestReconnectRetriesIO(t *testing.T) {
	for _, direction := range []string{"read", "write"} {
		t.Run(direction, func(t *testing.T) {
			old, closed := net.Pipe()
			closed.Close()
			next, peer := net.Pipe()
			defer peer.Close()
			peer.SetDeadline(time.Now().Add(2 * time.Second))
			next.SetDeadline(time.Now().Add(2 * time.Second))
			s := stream{conn: old, open: func() (net.Conn, error) { return next, nil }}
			defer s.close()
			data := []byte("packet")
			if direction == "read" {
				go peer.Write(data)
				buf := make([]byte, len(data))
				n, err := s.transfer(func(c net.Conn) (int, error) { return c.Read(buf) })
				if err != nil || string(buf[:n]) != "packet" {
					t.Fatalf("read %q, %v", buf[:n], err)
				}
			} else {
				got := make(chan string, 1)
				go func() { buf := make([]byte, len(data)); n, _ := peer.Read(buf); got <- string(buf[:n]) }()
				n, err := s.transfer(func(c net.Conn) (int, error) { return c.Write(data) })
				if err != nil || n != len(data) || <-got != "packet" {
					t.Fatal("write not retried")
				}
			}
			s.close()
			if _, err := s.transfer(func(c net.Conn) (int, error) { return c.Read(data) }); !errors.Is(err, net.ErrClosed) {
				t.Fatal("reopened closed stream")
			}
		})
	}
}

func TestPasswordLogin(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/por/login_auth.csp":
			fmt.Fprintf(w, "<Auth><TwfID>first</TwfID><RSA_ENCRYPT_KEY>%x</RSA_ENCRYPT_KEY><CSRF_RAND_CODE>nonce</CSRF_RAND_CODE></Auth>", key.N)
		case "/por/login_psw.csp":
			if r.Header.Get("Cookie") != "TWFID=first" || r.FormValue("svpn_name") != "student" || r.FormValue("svpn_req_randcode") != "nonce" || len(r.FormValue("svpn_password")) != 512 {
				t.Error("bad password submission")
			}
			fmt.Fprint(w, "<Auth><Result>1</Result><TwfID>second</TwfID></Auth>")
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	c := NewClient(t.Context(), Options{Server: strings.TrimPrefix(server.URL, "https://"), Username: "student", Password: "sample", UnderlayDialer: &net.Dialer{}})
	defer c.Close()
	c.httpClient = server.Client()
	if err := c.requestTwfID(); err != nil || c.twfID != "second" {
		t.Fatalf("session was not updated: %v", err)
	}
}

func TestStreamHandshakeReplies(t *testing.T) {
	for _, tc := range []struct {
		direction, reply byte
		want             error
	}{
		{sendStream, 2, nil}, {recvStream, 1, nil}, {sendStream, 8, ErrSangforShutdown}, {sendStream, 5, ErrSangforReconnectLater},
	} {
		if got := checkStreamReply(tc.direction, tc.reply); got != tc.want {
			t.Errorf("%v: %v", tc, got)
		}
	}
	if checkStreamReply(recvStream, 2) == nil || checkStreamReply(sendStream, 1) == nil {
		t.Fatal("accepted reply for wrong direction")
	}
}
