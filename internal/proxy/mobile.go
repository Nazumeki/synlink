package proxy

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/shadowsocks/go-shadowsocks2/socks"
)

func (s *Server) serveTCP(ctx context.Context, dial DialFunc) error {
	for {
		conn, err := s.mobile.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			peer := s.cipher.StreamConn(conn)
			addr, err := socks.ReadAddr(peer)
			if err != nil {
				return
			}
			conn.SetReadDeadline(time.Time{})
			target, err := dial(ctx, "tcp", addr.String())
			if err != nil {
				return
			}
			defer target.Close()
			relay(ctx, peer, peer, target)
		}()
	}
}

type flow struct{ peer, target string }

func serveUDP(ctx context.Context, pc net.PacketConn, dial DialFunc) error {
	// Each connected UDP socket has a fixed destination. One phone can
	// send packets to multiple destinations from the same source port.
	var flows sync.Map
	buf := make([]byte, 65535)
	for {
		n, peer, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return err
			}
			continue // unauthenticated datagram
		}
		addr := socks.SplitAddr(buf[:n])
		if addr == nil {
			continue
		}
		key := flow{peer.String(), addr.String()}
		value, found := flows.Load(key)
		if !found {
			target, err := dial(ctx, "udp", key.target)
			if err != nil {
				continue
			}
			value = target
			flows.Store(key, target)
			go func() {
				defer flows.Delete(key)
				defer target.Close()
				stop := context.AfterFunc(ctx, func() { target.Close() })
				defer stop()
				packet := make([]byte, 65535)
				header := socks.ParseAddr(key.target)
				if header == nil {
					return
				}
				copy(packet, header)
				for {
					target.SetReadDeadline(time.Now().Add(5 * time.Minute))
					size, err := target.Read(packet[len(header):])
					if err != nil {
						return
					}
					if _, err = pc.WriteTo(packet[:len(header)+size], peer); err != nil {
						return
					}
				}
			}()
		}
		value.(net.Conn).Write(buf[len(addr):n])
	}
}
