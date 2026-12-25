package atrust

import (
	"io"
	"net"
	"sync"
)

type l3Conn struct {
	incoming    <-chan []byte
	stopped     <-chan struct{}
	writePacket func([]byte) error
	closeCh     chan struct{}
	closeOnce   sync.Once
}

func (c *l3Conn) Read(p []byte) (n int, err error) {
	select {
	case data := <-c.incoming:
		if len(p) < len(data) {
			return 0, io.ErrShortBuffer
		}
		n = copy(p, data)
		return n, nil
	case <-c.closeCh:
		return 0, net.ErrClosed
	case <-c.stopped:
		return 0, io.EOF
	}
}

func (c *l3Conn) Write(p []byte) (n int, err error) {
	select {
	case <-c.closeCh:
		return 0, net.ErrClosed
	case <-c.stopped:
		return 0, net.ErrClosed
	default:
	}
	return len(p), c.writePacket(p)
}

func (c *l3Conn) Close() error {
	c.closeOnce.Do(func() { close(c.closeCh) })
	return nil
}

func (c *Client) NewL3Conn() (io.ReadWriteCloser, error) {
	t := c.l3Tunnel
	if t == nil {
		return nil, net.ErrClosed
	}
	return &l3Conn{incoming: t.dataChan, stopped: t.closeCh, writePacket: t.processIPv4, closeCh: make(chan struct{})}, nil
}
