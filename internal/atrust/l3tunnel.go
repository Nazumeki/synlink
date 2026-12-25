package atrust

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"synlink/internal/route"
)

type l3Tunnel struct {
	client *Client

	resourceIndex *route.IPIndex

	conns             map[string]*l3TunnelConn
	connsMu           sync.Mutex
	connecting        map[string]*l3TunnelConnectCall
	conntrackMgrs     map[string]*conntrackMgr
	connect           func(context.Context, string, *conntrackMgr) (*l3TunnelConn, error)
	reconnectInterval time.Duration

	dataChan  chan []byte
	closeCh   chan struct{}
	closeOnce sync.Once
}

type l3TunnelConnectCall struct {
	done chan struct{}
	conn *l3TunnelConn
	err  error
}

const (
	defaultReconnectInterval = 5 * time.Second
)

func newL3Tunnel(aTrustClient *Client) *l3Tunnel {
	t := &l3Tunnel{
		client:            aTrustClient,
		conns:             make(map[string]*l3TunnelConn),
		connecting:        make(map[string]*l3TunnelConnectCall),
		conntrackMgrs:     make(map[string]*conntrackMgr),
		reconnectInterval: defaultReconnectInterval,
		dataChan:          make(chan []byte, 4096),
		closeCh:           make(chan struct{}),
	}
	t.connect = aTrustClient.openNode
	t.resourceIndex = aTrustClient.resourceIndex
	return t
}

func (t *l3Tunnel) Close() {
	t.closeOnce.Do(func() {
		if t.closeCh != nil {
			close(t.closeCh)
		}
		t.connsMu.Lock()
		conns := make([]*l3TunnelConn, 0, len(t.conns))
		for _, conn := range t.conns {
			conns = append(conns, conn)
		}
		conntrackMgrs := make([]*conntrackMgr, 0, len(t.conntrackMgrs))
		for _, conntrackMgr := range t.conntrackMgrs {
			conntrackMgrs = append(conntrackMgrs, conntrackMgr)
		}
		t.conns = make(map[string]*l3TunnelConn)
		t.conntrackMgrs = make(map[string]*conntrackMgr)
		t.connsMu.Unlock()

		for _, conn := range conns {
			_ = conn.Close()
		}
		for _, conntrackMgr := range conntrackMgrs {
			conntrackMgr.close()
		}
	})
}

func (t *l3Tunnel) getConn(nodeGroupID string) (*l3TunnelConn, error) {
	t.connsMu.Lock()
	if conn := t.conns[nodeGroupID]; conn != nil {
		t.connsMu.Unlock()
		return conn, nil
	}
	if call := t.connecting[nodeGroupID]; call != nil {
		t.connsMu.Unlock()
		return t.waitConnectCall(call)
	}
	call := &l3TunnelConnectCall{done: make(chan struct{})}
	if t.connecting == nil {
		t.connecting = make(map[string]*l3TunnelConnectCall)
	}
	t.connecting[nodeGroupID] = call
	t.connsMu.Unlock()
	go t.connectWithRetry(nodeGroupID, call, true)
	return t.waitConnectCall(call)
}

func (t *l3Tunnel) waitConnectCall(call *l3TunnelConnectCall) (*l3TunnelConn, error) {
	select {
	case <-call.done:
		return call.conn, call.err
	case <-t.closeCh:
		return nil, net.ErrClosed
	}
}

func (t *l3Tunnel) connectConn(nodeGroupID string) (*l3TunnelConn, error) {
	addr := t.client.nodeAddress(nodeGroupID)

	if addr == "" {
		return nil, fmt.Errorf("no available node for group %s", nodeGroupID)
	}

	ctx, cancel := context.WithTimeout(t.client.lifecycleCtx, 10*time.Second)
	defer cancel()
	conntrackMgr, err := t.getConntrackMgr(nodeGroupID)
	if err != nil {
		return nil, err
	}
	return t.connect(ctx, addr, conntrackMgr)
}

func (t *l3Tunnel) getConntrackMgr(nodeGroupID string) (*conntrackMgr, error) {
	t.connsMu.Lock()
	defer t.connsMu.Unlock()
	select {
	case <-t.closeCh:
		return nil, net.ErrClosed
	default:
	}
	if t.conntrackMgrs == nil {
		t.conntrackMgrs = make(map[string]*conntrackMgr)
	}
	if manager := t.conntrackMgrs[nodeGroupID]; manager != nil {
		return manager, nil
	}
	manager := newConntrackMgr()
	t.conntrackMgrs[nodeGroupID] = manager
	return manager, nil
}

func (t *l3Tunnel) evictConn(nodeGroupID string, conn *l3TunnelConn) {
	t.connsMu.Lock()
	removed := false
	if existing := t.conns[nodeGroupID]; existing == conn {
		delete(t.conns, nodeGroupID)
		removed = true
	}
	t.connsMu.Unlock()
	if removed {
		_ = conn.Close()
	}
}

func (t *l3Tunnel) evictStaleConns(bestNodes map[string]string, majorNodeGroup string) {
	t.connsMu.Lock()
	stale := make([]*l3TunnelConn, 0)
	for group, conn := range t.conns {
		addr := bestNodes[group]
		if addr == "" {
			addr = bestNodes[majorNodeGroup]
		}
		if addr != "" && conn.addr != addr {
			delete(t.conns, group)
			stale = append(stale, conn)
		}
	}
	t.connsMu.Unlock()

	for _, conn := range stale {
		_ = conn.Close()
	}
}

func (t *l3Tunnel) forwardFromConn(nodeGroupID string, conn *l3TunnelConn) {
	for {
		pkt, err := conn.ReadPacket()
		if err != nil {
			t.evictConn(nodeGroupID, conn)
			t.startReconnect(nodeGroupID)
			return
		}
		select {
		case t.dataChan <- pkt:
		case <-t.closeCh:
			return
		case <-conn.closeCh:
			return
		}
	}
}

func (t *l3Tunnel) startReconnect(nodeGroupID string) {
	if t.client == nil || t.connect == nil {
		return
	}
	select {
	case <-t.closeCh:
		return
	default:
	}
	t.connsMu.Lock()
	if t.conns[nodeGroupID] != nil || t.connecting[nodeGroupID] != nil {
		t.connsMu.Unlock()
		return
	}
	if t.connecting == nil {
		t.connecting = make(map[string]*l3TunnelConnectCall)
	}
	call := &l3TunnelConnectCall{done: make(chan struct{})}
	t.connecting[nodeGroupID] = call
	t.connsMu.Unlock()
	go t.connectWithRetry(nodeGroupID, call, false)
}

func (t *l3Tunnel) connectWithRetry(nodeGroupID string, call *l3TunnelConnectCall, immediate bool) {
	interval := t.reconnectInterval
	if interval <= 0 {
		interval = defaultReconnectInterval
	}
	for attempt := 0; ; attempt++ {
		if !immediate || attempt > 0 {
			timer := time.NewTimer(interval)
			select {
			case <-timer.C:
			case <-t.closeCh:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				t.finishConnect(nodeGroupID, call, nil, net.ErrClosed)
				return
			}
		}
		conn, err := t.connectConn(nodeGroupID)
		if err == nil {
			t.finishConnect(nodeGroupID, call, conn, nil)
			return
		}
	}
}

func (t *l3Tunnel) finishConnect(nodeGroupID string, call *l3TunnelConnectCall, conn *l3TunnelConn, err error) {
	t.connsMu.Lock()
	if t.connecting[nodeGroupID] != call {
		t.connsMu.Unlock()
		if conn != nil {
			_ = conn.Close()
		}
		return
	}
	delete(t.connecting, nodeGroupID)
	if err == nil {
		select {
		case <-t.closeCh:
			err = net.ErrClosed
		default:
			t.conns[nodeGroupID] = conn
		}
	}
	call.conn = conn
	call.err = err
	close(call.done)
	t.connsMu.Unlock()
	if err != nil && conn != nil {
		_ = conn.Close()
	} else if err == nil {
		go t.forwardFromConn(nodeGroupID, conn)
	}
}
