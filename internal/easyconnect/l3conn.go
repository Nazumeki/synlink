package easyconnect

import (
	"io"
	"net"
	"sync"
)

// Each direction has a separate TLS connection. Close must be able to
// interrupt a blocked operation without waiting for its I/O lock.
type stream struct {
	ioMu sync.Mutex
	mu   sync.Mutex
	conn net.Conn
	open func() (net.Conn, error)
}

func (s *stream) transfer(op func(net.Conn) (int, error)) (int, error) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	for retry := 0; ; retry++ {
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		if conn == nil {
			return 0, net.ErrClosed
		}
		n, err := op(conn)
		// A partial write cannot safely be replayed.
		if err == nil || n > 0 || retry == 5 {
			return n, err
		}
		s.mu.Lock()
		closed := s.conn == nil
		s.mu.Unlock()
		if closed {
			return 0, net.ErrClosed
		}
		conn.Close()
		next, err := s.open()
		if err != nil {
			return 0, err
		}
		s.mu.Lock()
		if s.conn == nil {
			s.mu.Unlock()
			next.Close()
			return 0, net.ErrClosed
		}
		s.conn = next
		s.mu.Unlock()
	}
}

func (s *stream) close() {
	s.mu.Lock()
	conn := s.conn
	s.conn = nil
	s.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
}

type L3Conn struct{ send, recv stream }

func (c *L3Conn) Read(p []byte) (int, error) {
	return c.recv.transfer(func(conn net.Conn) (int, error) { return conn.Read(p) })
}
func (c *L3Conn) Write(p []byte) (int, error) {
	return c.send.transfer(func(conn net.Conn) (int, error) { return conn.Write(p) })
}
func (c *L3Conn) Close() error {
	c.send.close()
	c.recv.close()
	return nil
}
func (c *Client) NewL3Conn() (io.ReadWriteCloser, error) {
	l := &L3Conn{}
	l.send.open = func() (net.Conn, error) { return c.openStream(sendStream) }
	l.recv.open = func() (net.Conn, error) { return c.openStream(recvStream) }
	var err error
	if l.send.conn, err = l.send.open(); err != nil {
		return nil, err
	}
	if l.recv.conn, err = l.recv.open(); err != nil {
		l.send.close()
		return nil, err
	}
	return l, nil
}
