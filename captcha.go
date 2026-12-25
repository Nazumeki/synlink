package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed captcha.html
var captchaPageHTML string

// serveCaptchaInBrowser starts a temporary HTTP server to display the captcha
// image in the user's browser and waits for the user to click on character
// positions and submit the coordinates.
func serveCaptchaInBrowser(imgData []byte) (string, error) {
	const timeout = 5 * time.Minute
	resultCh := make(chan string, 1)

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(captchaPageHTML))
	})

	mux.HandleFunc("/captcha.img", func(w http.ResponseWriter, r *http.Request) {
		contentType := http.DetectContentType(imgData)
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Write(imgData)
	})

	mux.HandleFunc("/submit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		code := r.FormValue("code")
		if code == "" {
			http.Error(w, "empty code", http.StatusBadRequest)
			return
		}
		normalized, err := canonicalizeGraphCheckCode(code, imgData)
		if err != nil {
			http.Error(w, "invalid code: "+err.Error(), http.StatusBadRequest)
			return
		}
		select {
		case resultCh <- normalized:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok"))
		default:
			http.Error(w, "already submitted", http.StatusConflict)
		}
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("failed to start captcha server: %w", err)
	}

	srv := &http.Server{Handler: http.NewCrossOriginProtection().Handler(mux), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second}
	defer srv.Close()

	go srv.Serve(listener)

	addr := fmt.Sprintf("http://%s", listener.Addr().String())
	fmt.Printf("Open %s to complete the verification image.\n", addr)

	select {
	case code := <-resultCh:
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
		return code, nil
	case <-time.After(timeout):

		return "", fmt.Errorf("captcha input timed out after %v", timeout)
	}
}

type graphCheckCodePayload struct {
	Coordinates [][]int `json:"coordinates"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
}

type graphCheckCodePoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func canonicalizeGraphCheckCode(raw string, imgData []byte) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty graph check code")
	}

	if payload, ok := parseGraphCheckCodeObject(trimmed); ok {
		if payload.Width <= 0 || payload.Height <= 0 {
			w, h, err := decodeImageSize(imgData)
			if err != nil {
				return "", fmt.Errorf("graph check code width/height missing and image size unavailable: %w", err)
			}
			payload.Width = w
			payload.Height = h
		}
		return marshalGraphCheckCode(payload)
	}

	if payload, ok := parseGraphCheckCodePointObjectArray(trimmed); ok {
		w, h, err := decodeImageSize(imgData)
		if err != nil {
			return "", fmt.Errorf("failed to decode captcha image size: %w", err)
		}
		payload.Width = w
		payload.Height = h
		return marshalGraphCheckCode(payload)
	}

	if payload, ok := parseGraphCheckCodeTupleArray(trimmed); ok {
		w, h, err := decodeImageSize(imgData)
		if err != nil {
			return "", fmt.Errorf("failed to decode captcha image size: %w", err)
		}
		payload.Width = w
		payload.Height = h
		return marshalGraphCheckCode(payload)
	}

	return "", fmt.Errorf("unsupported graph check code format")
}

func parseGraphCheckCodeObject(raw string) (graphCheckCodePayload, bool) {
	var payload graphCheckCodePayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return graphCheckCodePayload{}, false
	}
	if !isValidCoordinates(payload.Coordinates) {
		return graphCheckCodePayload{}, false
	}
	return payload, true
}

func parseGraphCheckCodePointObjectArray(raw string) (graphCheckCodePayload, bool) {
	var points []graphCheckCodePoint
	if err := json.Unmarshal([]byte(raw), &points); err != nil {
		return graphCheckCodePayload{}, false
	}
	if len(points) == 0 {
		return graphCheckCodePayload{}, false
	}
	coordinates := make([][]int, 0, len(points))
	for _, p := range points {
		coordinates = append(coordinates, []int{p.X, p.Y})
	}
	if !isValidCoordinates(coordinates) {
		return graphCheckCodePayload{}, false
	}
	return graphCheckCodePayload{Coordinates: coordinates}, true
}

func parseGraphCheckCodeTupleArray(raw string) (graphCheckCodePayload, bool) {
	var coordinates [][]int
	if err := json.Unmarshal([]byte(raw), &coordinates); err != nil {
		return graphCheckCodePayload{}, false
	}
	if !isValidCoordinates(coordinates) {
		return graphCheckCodePayload{}, false
	}
	return graphCheckCodePayload{Coordinates: coordinates}, true
}

func isValidCoordinates(coordinates [][]int) bool {
	if len(coordinates) == 0 {
		return false
	}
	for _, pair := range coordinates {
		if len(pair) != 2 {
			return false
		}
	}
	return true
}

func decodeImageSize(imgData []byte) (int, int, error) {
	if len(imgData) == 0 {
		return 0, 0, fmt.Errorf("empty image data")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(imgData))
	if err != nil {
		return 0, 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, fmt.Errorf("invalid image dimensions: %dx%d", cfg.Width, cfg.Height)
	}
	return cfg.Width, cfg.Height, nil
}

func marshalGraphCheckCode(payload graphCheckCodePayload) (string, error) {
	if !isValidCoordinates(payload.Coordinates) {
		return "", fmt.Errorf("invalid coordinates")
	}
	if payload.Width <= 0 || payload.Height <= 0 {
		return "", fmt.Errorf("invalid dimensions: %dx%d", payload.Width, payload.Height)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func fileCaptcha(image []byte) (string, error) {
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
	return ask(fmt.Sprintf("Open %s and enter the verification code: ", file.Name()))
}
