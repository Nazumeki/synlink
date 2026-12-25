package login

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed captcha.html
var captchaPage string

// The browser reports clicks in the image's original pixel coordinates.
type graphCode struct {
	Coordinates [][]*int `json:"coordinates"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
}

func (c graphCode) valid() bool {
	if c.Width <= 0 || c.Height <= 0 || len(c.Coordinates) == 0 {
		return false
	}
	for _, p := range c.Coordinates {
		if len(p) != 2 || p[0] == nil || p[1] == nil {
			return false
		}
		x, y := *p[0], *p[1]
		if x < 0 || x >= c.Width || y < 0 || y >= c.Height {
			return false
		}
	}
	return true
}

func (t terminal) browserCaptcha(image []byte) (string, error) {
	result := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, captchaPage)
	})
	mux.HandleFunc("GET /captcha.img", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", http.DetectContentType(image))
		w.Header().Set("Cache-Control", "no-store")
		w.Write(image)
	})
	mux.HandleFunc("POST /submit", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		var code graphCode
		if err != nil || json.Unmarshal(body, &code) != nil || !code.valid() {
			http.Error(w, "invalid image coordinates", http.StatusBadRequest)
			return
		}
		data, err := json.Marshal(code)
		if err != nil {
			http.Error(w, "cannot encode coordinates", http.StatusInternalServerError)
			return
		}
		select {
		case result <- string(data):
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "already submitted", http.StatusConflict)
		}
	})

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("start captcha server: %w", err)
	}
	srv := &http.Server{
		Handler:     http.NewCrossOriginProtection().Handler(mux),
		ReadTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second,
	}
	defer srv.Close()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	fmt.Fprintf(t.out, "Open http://%s to complete the verification image.\n", listener.Addr())

	const timeout = 5 * time.Minute
	select {
	case code := <-result:
		// Let the browser receive its confirmation before closing the listener.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
		return code, nil
	case err := <-done:
		return "", fmt.Errorf("serve captcha: %w", err)
	case <-time.After(timeout):
		return "", fmt.Errorf("captcha input timed out after %v", timeout)
	}
}

func (t terminal) fileCaptcha(image []byte) (string, error) {
	file, err := os.CreateTemp("", "synlink-*.png")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(image)
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return t.ask(fmt.Sprintf("Open %s and enter the verification code: ", file.Name()))
}
