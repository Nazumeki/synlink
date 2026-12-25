package atrust

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"time"
)

func parseIPAuthResponse(data []byte) error {
	var response authResponseSID
	if err := json.Unmarshal(data, &response); err != nil {
		return fmt.Errorf("failed to parse IP tunnel auth response: %w", err)
	}
	if response.Code != 0 {
		return fmt.Errorf("IP tunnel authentication failed (code %d): %s", response.Code, response.Message)
	}
	return nil
}

func readIPTunnelResponses(reader io.Reader, requireAuthPayload bool) ([]net.IP, error) {
	method := make([]byte, 2)
	if _, err := io.ReadFull(reader, method); err != nil {
		return nil, err
	}
	if method[0] != 0x05 || method[1] != 0xD0 {
		return nil, fmt.Errorf("unexpected IP tunnel auth method response: %x", method)
	}

	authHeader := make([]byte, 4)
	if _, err := io.ReadFull(reader, authHeader); err != nil {
		return nil, err
	}
	if authHeader[0] != 0x53 {
		return nil, fmt.Errorf("unexpected IP tunnel auth response version: 0x%02x", authHeader[0])
	}
	authLength := int(binary.BigEndian.Uint16(authHeader[2:4]))
	authPayload := make([]byte, authLength)
	if _, err := io.ReadFull(reader, authPayload); err != nil {
		return nil, err
	}
	if authHeader[1] != 0 {
		return nil, fmt.Errorf("IP tunnel authentication status %d", authHeader[1])
	}
	// The initial IP request requires a reply body. Later packet connections can receive status alone.
	if requireAuthPayload || len(authPayload) > 0 {
		if err := parseIPAuthResponse(authPayload); err != nil {
			return nil, err
		}
	}
	vipHeader := make([]byte, 4)
	if _, err := io.ReadFull(reader, vipHeader); err != nil {
		return nil, err
	}
	vipLength, err := parseInitialVIPHeader(vipHeader)
	if err != nil {
		return nil, err
	}
	vipData := make([]byte, vipLength)
	if _, err := io.ReadFull(reader, vipData); err != nil {
		return nil, err
	}
	return parseVirtualIPData(vipData), nil
}

func (c *Client) getIP() error {
	addr := c.bestNodes[c.majorNodeGroup]
	if addr == "" {
		for _, node := range c.bestNodes {
			addr = node
			break
		}
	}
	if addr == "" {
		return fmt.Errorf("no reachable node for ip request")
	}

	ctx, cancel := context.WithTimeout(c.lifecycleCtx, 10*time.Second)
	defer cancel()
	conn, err := c.dialTLS(ctx, addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	authPayload, err := json.Marshal(authRequestSID{Sid: c.info.sid})
	if err != nil {
		return fmt.Errorf("failed to marshal IP tunnel auth request: %w", err)
	}
	msg := wrapAuthReqData(authPayload, 1)
	if _, err := conn.Write(msg); err != nil {
		return err
	}

	ips, err := readIPTunnelResponses(conn, true)
	if err != nil {
		return err
	}
	if len(ips) == 0 || ips[0].To4() == nil {
		return fmt.Errorf("gateway did not assign an IPv4 address")
	}
	c.setIP(ips[0])
	return nil
}
