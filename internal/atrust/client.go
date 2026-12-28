package atrust

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"synlink/internal/atrust/auth"
	"synlink/internal/route"
)

type Client struct {
	info    clientInfo
	signKey [32]byte

	serverAddress   string
	resourceIndex   *route.IPIndex
	domainResources route.Domains
	dnsResource     map[string][]net.IP
	dnsServer       string

	majorNodeGroup string
	nodeGroups     map[string]nodeGroup
	bestNodes      map[string]string
	nodesMu        sync.RWMutex

	ipMu sync.RWMutex
	ip   net.IP // Client IP

	ipUpdateMu      sync.Mutex
	ipUpdateHandler func(net.IP) error

	l3Tunnel *l3Tunnel

	lifecycleCtx     context.Context
	lifecycleCancel  context.CancelFunc
	closeOnce        sync.Once
	underlayDialer   *net.Dialer
	tcpTunnelZeroRTT bool
}

func NewClient(ctx context.Context, dialer *net.Dialer) *Client {
	ctx, cancel := context.WithCancel(ctx)
	return &Client{underlayDialer: dialer, lifecycleCtx: ctx, lifecycleCancel: cancel}
}

func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.lifecycleCancel()
		tunnel := c.l3Tunnel
		if tunnel != nil {
			tunnel.Close()
		}
	})
}

func (c *Client) IP() (net.IP, error) {
	c.ipMu.RLock()
	defer c.ipMu.RUnlock()
	if c.ip == nil {
		return nil, errors.New("IP not available")
	}

	return append(net.IP(nil), c.ip.To4()...), nil
}

func (c *Client) setIP(ip net.IP) {
	c.ipMu.Lock()
	c.ip = append(net.IP(nil), ip...)
	c.ipMu.Unlock()
}

func (c *Client) SetIPUpdateHandler(handler func(net.IP) error) {
	c.ipUpdateMu.Lock()
	c.ipUpdateHandler = handler
	c.ipUpdateMu.Unlock()
}

// Serialize refreshes from concurrent node connections. Publish an address
// only after the packet stack has accepted it.
func (c *Client) updateVIP(ips []net.IP) {
	c.ipUpdateMu.Lock()
	defer c.ipUpdateMu.Unlock()
	if c.ipUpdateHandler == nil {
		return
	}
	for _, ip := range ips {
		next := ip.To4()
		if next == nil {
			continue
		}
		current, _ := c.IP()
		if !current.Equal(next) && c.ipUpdateHandler(append(net.IP(nil), next...)) == nil {
			c.setIP(next)
		}
		return
	}
}

func (c *Client) Routes() route.Config {
	return route.Config{IPs: c.resourceIndex, Domains: c.domainResources, Hosts: c.dnsResource, DNSServer: c.dnsServer, Tunnel: c.dialTCP}
}

func (c *Client) Setup(server string, sess *auth.Session, method auth.Credentials) error {
	c.serverAddress = server
	info, err := sess.ServerVersionInfo()
	if err != nil {
		return err
	}
	c.tcpTunnelZeroRTT = info.TCPTunnelZeroRTT()
	var device [16]byte
	rand.Read(device[:])
	c.info.deviceID = hex.EncodeToString(device[:])
	c.info.connectionID = buildConnectionID(c.info.deviceID)
	rand.Read(c.signKey[:])
	result, err := sess.Login(method, c.info.deviceID)
	if err != nil {
		return err
	}

	c.info.username, c.info.sid = result.Username, result.SID
	data, err := sess.ClientResource()
	if err != nil {
		return err
	}
	if err = c.parseResource(data); err != nil {
		return err
	}
	c.bestNodes = selectBestNodes(c.nodeGroups, c.probeGroups)
	if err = c.getIP(); err != nil {
		return err
	}
	c.l3Tunnel = newL3Tunnel(c)
	go c.updateBestNodes(c.lifecycleCtx, 5*time.Minute)
	return nil
}

func buildConnectionID(deviceID string) string {
	sum := md5.Sum([]byte(deviceID))
	return fmt.Sprintf("%X-%d", sum, time.Now().UnixMicro())
}

func (c *Client) dialTLS(ctx context.Context, address string) (*tls.Conn, error) {
	d := tls.Dialer{NetDialer: c.underlayDialer, Config: &tls.Config{SessionTicketsDisabled: true}}
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return conn.(*tls.Conn), nil
}
