package easyconnect

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/refraction-networking/utls"
)

var (
	ErrSangforShutdown       = errors.New("sangfor: session terminated")
	ErrSangforReconnectLater = errors.New("sangfor: reconnect later")
)

// Create a special TLS connection to the VPN server
func (c *Client) tlsConn(ctx context.Context) (*tls.UConn, error) {
	// Dial the VPN server
	dialConn, err := c.underlayDialer.DialContext(ctx, "tcp", c.server)
	if err != nil {
		return nil, err
	}

	// Use uTLS to construct a weird TLS Client Hello (required by Sangfor)
	// The VPN and HTTP Server share port 443, Sangfor uses a special SessionID to distinguish them
	conn := tls.UClient(dialConn, &tls.Config{
		ServerName: c.hostname(),
	}, tls.HelloCustom)

	random := make([]byte, 32)
	_, _ = rand.Read(random) // Ignore err
	_ = conn.SetClientRandom(random)
	_ = conn.SetTLSVers(tls.VersionTLS11, tls.VersionTLS11, []tls.TLSExtension{})
	conn.HandshakeState.Hello.Vers = tls.VersionTLS11
	conn.HandshakeState.Hello.CipherSuites = []uint16{tls.TLS_RSA_WITH_RC4_128_SHA, tls.FAKE_TLS_EMPTY_RENEGOTIATION_INFO_SCSV}
	conn.HandshakeState.Hello.CompressionMethods = []uint8{0}
	conn.HandshakeState.Hello.SessionId = []byte{'L', '3', 'I', 'P', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	conn.Extensions = []tls.TLSExtension{&tls.GenericExtension{Id: 15, Data: []byte{1}}}
	clearDeadline, err := armConnectionContext(ctx, conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	defer clearDeadline()
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return conn, nil
}

const (
	sendStream byte = 0x05
	recvStream byte = 0x06
)

func (c *Client) openStream(direction byte) (net.Conn, error) {
	if c.token == nil {
		return nil, errors.New("token is nil")
	}

	ctx, cancel := c.rawRequestContext()
	defer cancel()
	conn, err := c.tlsConn(ctx)
	if err != nil {
		return nil, err
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_ = conn.Close()
		}
	}()
	clearDeadline, err := armConnectionContext(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer clearDeadline()

	var message [64]byte
	message[0] = direction
	copy(message[4:52], c.token[:])
	copy(message[60:], c.ipReverse)
	if _, err = conn.Write(message[:]); err != nil {
		return nil, err
	}
	var reply [1500]byte
	n, err := conn.Read(reply[:])
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if err := checkStreamReply(direction, reply[0]); err != nil {
		return nil, err
	}
	succeeded = true
	return conn, nil
}

func checkStreamReply(direction, reply byte) error {
	if (direction == recvStream && reply == 1) || (direction == sendStream && reply == 2) {
		return nil
	}
	switch reply {
	case 8:
		return ErrSangforShutdown
	case 5, 6, 7, 9:
		return ErrSangforReconnectLater
	default:
		return fmt.Errorf("unexpected reply 0x%02x for stream 0x%02x", reply, direction)
	}
}
