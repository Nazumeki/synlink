package atrust

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"
)

const probeCount = 3

type nodeGroup struct {
	WAN []string
	LAN []string
}

type nodeGroupsProbeFunc func(map[string][]string) map[string]string

func selectBestNodes(nodeGroups map[string]nodeGroup, probe nodeGroupsProbeFunc) map[string]string {
	wanNodeGroups := make(map[string][]string, len(nodeGroups))
	for group, nodes := range nodeGroups {
		wanNodeGroups[group] = nodes.WAN
	}
	bestNodes := probe(wanNodeGroups)

	fallbackNodeGroups := make(map[string][]string)
	for group, nodes := range nodeGroups {
		if bestNodes[group] == "" && len(nodes.LAN) > 0 {
			fallbackNodeGroups[group] = nodes.LAN
		}
	}

	if len(fallbackNodeGroups) == 0 {
		return bestNodes
	}
	for group, node := range probe(fallbackNodeGroups) {
		bestNodes[group] = node
	}
	return bestNodes
}

func (c *Client) nodeAddress(group string) string {
	c.nodesMu.RLock()
	defer c.nodesMu.RUnlock()
	if address := c.bestNodes[group]; address != "" {
		return address
	}
	return c.bestNodes[c.majorNodeGroup]
}

func (c *Client) probeGroups(groups map[string][]string) map[string]string {
	best := make(map[string]string)
	for group, nodes := range groups {
		if c.lifecycleCtx.Err() != nil {
			break
		}
		scores := make([]time.Duration, len(nodes))
		var wg sync.WaitGroup
		for i, node := range nodes {
			host, port, err := net.SplitHostPort(node)
			p, parseErr := strconv.ParseUint(port, 10, 16)
			if err != nil || host == "" || parseErr != nil || p == 0 {
				continue
			}
			wg.Go(func() { scores[i] = c.probeNode(node) })
		}
		wg.Wait()
		var fastest time.Duration
		for i, score := range scores {
			if score > 0 && (fastest == 0 || score < fastest) {
				best[group], fastest = nodes[i], score
			}
		}
	}
	return best
}

func (c *Client) probeNode(node string) time.Duration {
	var total time.Duration
	var successes int
	for attempt := range probeCount {
		if attempt > 0 {
			select {
			case <-c.lifecycleCtx.Done():
				return 0
			case <-time.After(500 * time.Millisecond):
			}
		}
		ctx, cancel := context.WithTimeout(c.lifecycleCtx, time.Second)
		start := time.Now()
		conn, err := c.dialTLS(ctx, node)
		cancel()
		if err == nil {
			total += time.Since(start)
			successes++
			conn.Close()
		}
	}
	return nodeProbeScore(total, successes)
}

// Penalize each failed handshake by its timeout. Zero marks an unreachable node.
func nodeProbeScore(total time.Duration, successes int) time.Duration {
	if successes == 0 {
		return 0
	}
	return total/time.Duration(successes) + time.Duration(probeCount-successes)*time.Second
}

func (c *Client) updateBestNodes(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		bestNodes := selectBestNodes(c.nodeGroups, c.probeGroups)
		c.nodesMu.Lock()
		c.bestNodes = bestNodes
		c.nodesMu.Unlock()

		c.l3Tunnel.evictStaleConns(bestNodes, c.majorNodeGroup)
	}
}
