package login

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBrowserCaptcha(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\n")
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	var got string
	go func() {
		var err error
		got, err = (terminal{out: writer}).browserCaptcha(image)
		writer.CloseWithError(err)
		done <- err
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	base, _, _ := strings.Cut(strings.TrimPrefix(line, "Open "), " ")
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("unexpected verification URL %q", base)
	}
	client := http.Client{Timeout: 3 * time.Second}
	for path, want := range map[string]string{"/": captchaPage, "/captcha.img": string(image)} {
		resp, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || string(body) != want {
			t.Fatalf("GET %s: %s, %v", path, resp.Status, err)
		}
	}
	const valid = `{"coordinates":[[0,0],[299,149]],"width":300,"height":150}`
	for _, tc := range []struct {
		body, origin string
		status       int
	}{
		{valid, "https://unrelated.example", http.StatusForbidden},
		{`[{"x":1,"y":2}]`, "", http.StatusBadRequest},
		{`[[1,2]]`, "", http.StatusBadRequest},
		{`{"coordinates":[[1,2]]}`, "", http.StatusBadRequest},
		{`{"coordinates":"bad","width":300,"height":150}`, "", http.StatusBadRequest},
		{`{"coordinates":[[1,null]],"width":300,"height":150}`, "", http.StatusBadRequest},
		{`{"coordinates":[[300,1]],"width":300,"height":150}`, "", http.StatusBadRequest},
		{`{"coordinates":[[1,-1]],"width":300,"height":150}`, "", http.StatusBadRequest},
		{valid, base, http.StatusOK},
	} {
		req, err := http.NewRequest(http.MethodPost, base+"/submit", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Fatalf("POST %s from %q: got %s, want %d", tc.body, tc.origin, resp.Status, tc.status)
		}
	}
	select {
	case err := <-done:
		if err != nil || got != valid {
			t.Fatalf("returned %q, %v", got, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("captcha server did not stop after submission")
	}
}

func TestFileCaptcha(t *testing.T) {
	for _, input := range []string{"1234\n", ""} {
		var output bytes.Buffer
		term := terminal{in: strings.NewReader(input), out: &output}
		got, err := term.fileCaptcha([]byte("image"))
		if (err != nil) != (input == "") || got != strings.TrimSpace(input) {
			t.Fatalf("file captcha returned %q, %v", got, err)
		}
		path, _, ok := strings.Cut(strings.TrimPrefix(output.String(), "Open "), " and enter")
		if _, err := os.Stat(path); !ok || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temporary image not cleaned up: %q, %v", path, err)
		}
	}
}
