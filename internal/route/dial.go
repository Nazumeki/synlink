package route

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
)

var ErrResourceNotFound = errors.New("resource not found")

// A resource describes one service advertised by the gateway. Domain rules
// are keyed by name and leave the IP range empty.
type Resource struct {
	IPMin, IPMax                 net.IP
	PortMin, PortMax             int
	Protocol                     string
	AppID, NodeGroupID           string
	EnableTCPPrefL3, AddrPretend bool
}

func (r *Resource) SetPorts(low, high string) bool {
	start, err := strconv.ParseUint(low, 10, 16)
	if err != nil {
		return false
	}
	end, err := strconv.ParseUint(high, 10, 16)
	if err != nil || end < start {
		return false
	}
	r.PortMin, r.PortMax = int(start), int(end)
	return true
}

func (r Resource) matches(network string, port int) bool {
	return (r.Protocol == network || r.Protocol == "all") && (network == "icmp" || r.PortMin <= port && port <= r.PortMax)
}

type Domains map[string][]Resource

// Check each label boundary, most specific first. A leading dot requires a
// subdomain. A bare domain covers both the apex and its subdomains.
func (d Domains) Match(host, network string, port int) (Resource, bool) {
	var first Resource
	found := false
	for host != "" {
		for _, r := range d[host] {
			if !r.matches(network, port) {
				continue
			}
			if network != "tcp" || !r.EnableTCPPrefL3 {
				return r, true
			}
			if !found {
				first, found = r, true
			}
		}
		if host[0] == '.' {
			host = host[1:]
			continue
		}
		dot := strings.IndexByte(host, '.')
		if dot < 0 {
			break
		}
		host = host[dot:]
	}
	return first, found
}

type Config struct {
	IPs       *IPIndex
	Domains   Domains
	Hosts     map[string][]net.IP
	DNSServer string
	// Tunnel is optional. Gateways without an application tunnel use the packet stack.
	Tunnel func(context.Context, *net.TCPAddr, string, Resource) (net.Conn, error)
}

type Stack interface {
	DialTCP(context.Context, *net.TCPAddr) (net.Conn, error)
	DialUDP(context.Context, *net.UDPAddr) (net.Conn, error)
}

type Dialer struct {
	stack  Stack
	config Config
	dns    *resolver
}

func New(stack Stack, config Config) *Dialer {
	domains := make(Domains, len(config.Domains))
	for name, rules := range config.Domains {
		key := strings.TrimPrefix(normalizeHostname(name), "*")
		domains[key] = append(domains[key], rules...)
	}
	config.Domains = domains
	d := &Dialer{stack: stack, config: config}
	remote := net.ParseIP(config.DNSServer).To4()
	d.dns = newResolver(remote, config.Hosts, func(ctx context.Context, network string) (net.Conn, error) {
		// Gateway DNS must stay on the VPN even without a matching proxy rule.
		rule, _ := config.IPs.service(remote, network, 53)
		return d.dialVPN(ctx, network, remote, 53, "", rule)
	})
	return d
}

func (d *Dialer) Close() { d.dns.close() }

func (d *Dialer) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, portString, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portString)
	host = normalizeHostname(host)
	if err != nil || port < 1 || port > 65535 || host == "" || (network != "tcp" && network != "udp") {
		return nil, errors.New("invalid proxy destination")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ip := net.ParseIP(host)
	if ip == nil {
		ip, err = d.dns.resolve(ctx, host)
		if err != nil {
			return nil, err
		}
	} else {
		host = ""
	}
	if ip4 := ip.To4(); ip4 != nil {
		if rule, ok := d.config.Domains.Match(host, network, port); ok {
			return d.dialVPN(ctx, network, ip4, port, host, rule)
		}
		if rule, ok := d.config.IPs.service(ip4, network, port); ok {
			return d.dialVPN(ctx, network, ip4, port, "", rule)
		}
	}
	return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), portString))
}

func (d *Dialer) dialVPN(ctx context.Context, network string, ip net.IP, port int, domain string, rule Resource) (net.Conn, error) {
	if network == "udp" {
		return d.stack.DialUDP(ctx, &net.UDPAddr{IP: ip, Port: port})
	}
	addr := &net.TCPAddr{IP: ip, Port: port}
	if d.config.Tunnel != nil && !rule.EnableTCPPrefL3 {
		if domain != "" && rule.AppID == "" {
			// The IP grant authorizes only the resolved address, not the hostname.
			grant, ok := d.config.IPs.tcpTunnel(ip, port)
			if !ok {
				return nil, ErrResourceNotFound
			}
			rule, domain = grant, ""
		}
		return d.config.Tunnel(ctx, addr, domain, rule)
	}
	return d.stack.DialTCP(ctx, addr)
}
