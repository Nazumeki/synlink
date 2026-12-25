package proxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"time"
)

func httpHandler(ctx context.Context, transport *http.Transport) http.Handler {
	forward := &httputil.ReverseProxy{
		Transport:    transport,
		Rewrite:      func(r *httputil.ProxyRequest) { r.Out.Host = r.Out.URL.Host },
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) },
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			if r.URL.Host == "" || (r.URL.Scheme != "http" && r.URL.Scheme != "https") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			forward.ServeHTTP(w, r)
			return
		}
		target, err := transport.DialContext(r.Context(), "tcp", r.Host)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer target.Close()
		peer, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer peer.Close()
		if _, err = io.WriteString(peer, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		// The browser can send TLS bytes with the CONNECT request.
		relay(ctx, peer, buf.Reader, target)
	})
}

func relay(ctx context.Context, peer net.Conn, input io.Reader, target net.Conn) {
	done := make(chan struct{}, 2)
	copyStream := func(dst net.Conn, src io.Reader) {
		io.Copy(dst, src)
		if half, ok := dst.(interface{ CloseWrite() error }); ok {
			half.CloseWrite()
		}
		dst.SetReadDeadline(time.Now().Add(5 * time.Second))
		done <- struct{}{}
	}
	go copyStream(target, input)
	go copyStream(peer, target)
	for range 2 {
		select {
		case <-ctx.Done():
			return
		case <-done:
		}
	}
}
