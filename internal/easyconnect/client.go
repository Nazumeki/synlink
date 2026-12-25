package easyconnect

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"synlink/internal/route"
)

const (
	easyConnectHTTPTimeout           = 30 * time.Second
	easyConnectResponseHeaderTimeout = 15 * time.Second
	easyConnectRawRequestTimeout     = 15 * time.Second
)

type Options struct {
	Prompt                     func(string) (string, error)
	Captcha                    func([]byte) (string, error)
	Server, Username, Password string
	UnderlayDialer             *net.Dialer
}

type Client struct {
	prompt   func(string) (string, error)
	captcha  func([]byte) (string, error)
	server   string
	username string
	password string

	httpClient     *http.Client
	underlayDialer *net.Dialer

	twfID string
	token *[48]byte

	ipResources []route.Resource
	dnsResource map[string][]net.IP
	dnsServer   string

	ip        net.IP // Client IP
	ipReverse []byte

	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	requestIPConn   net.Conn
	requestIPConnMu sync.Mutex
	closeOnce       sync.Once
}

func NewClient(options Options) *Client {
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	c := &Client{prompt: options.Prompt, captcha: options.Captcha,
		server:          options.Server,
		username:        options.Username,
		password:        options.Password,
		httpClient:      &http.Client{Timeout: easyConnectHTTPTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		underlayDialer:  options.UnderlayDialer,
		lifecycleCtx:    lifecycleCtx,
		lifecycleCancel: lifecycleCancel,
	}
	c.httpClient.Transport = &http.Transport{DialContext: c.underlayDialer.DialContext, ResponseHeaderTimeout: easyConnectResponseHeaderTimeout}
	return c
}

// Close releases background resources held by the client. Safe to call
// multiple times.
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.lifecycleCancel()
		c.httpClient.CloseIdleConnections()
		c.requestIPConnMu.Lock()
		if c.requestIPConn != nil {
			_ = c.requestIPConn.Close()
			c.requestIPConn = nil
		}
		c.requestIPConnMu.Unlock()
	})
}

func (c *Client) IP() (net.IP, error) {
	if c.ip == nil {
		return nil, errors.New("IP not available")
	}

	return c.ip.To4(), nil
}

func (c *Client) Routes() route.Config {
	return route.Config{IPs: route.NewIPIndex(c.ipResources), Hosts: c.dnsResource, DNSServer: c.dnsServer}
}

func (c *Client) Setup() error {
	if c.underlayDialer == nil {
		return errors.New("underlay dialer is required")
	}
	if err := c.requestTwfID(); err != nil {
		return err
	}

	c.password = ""
	err := c.requestToken()
	if err != nil {
		return err
	}

	startTime := time.Now()

	// Then we get the resources from server
	resources, err := c.request(http.MethodGet, "/por/rclist.csp", nil)
	if err != nil {
		return err
	}
	if err = c.parseResources(resources); err != nil {
		return err
	}

	// Error may occur if we request too fast
	if time.Since(startTime) < time.Second {
		time.Sleep(time.Second - time.Since(startTime))
	}

	// Finally, use the token to get client IP
	err = c.requestIP()
	if err != nil {
		return err
	}

	// Refresh the session before the gateway's idle timeout.
	go c.sessionKeepAliveLoop()
	return nil
}

func (c *Client) rawRequestContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.lifecycleCtx, easyConnectRawRequestTimeout)
}

func armConnectionContext(ctx context.Context, conn net.Conn) (func(), error) {
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}
	stopCancel := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	return func() {
		stopCancel()
		_ = conn.SetDeadline(time.Time{})
	}, nil
}

func (c *Client) sessionKeepAliveLoop() {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.lifecycleCtx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(c.lifecycleCtx, 10*time.Second)
			err := c.requestUpdateSession(ctx)
			cancel()
			if err == errNotFound {
				return
			}
		}
	}
}

func (c *Client) hostname() string { host, _, _ := net.SplitHostPort(c.server); return host }
