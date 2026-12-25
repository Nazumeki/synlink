package easyconnect

import (
	"encoding/xml"
	"errors"
	"net"
	"strings"

	"synlink/internal/route"
)

type resourceRule struct {
	Type     string `xml:"type,attr"`
	Protocol string `xml:"proto,attr"`
	Hosts    string `xml:"host,attr"`
	Ports    string `xml:"port,attr"`
}

func (c *Client) parseResources(data []byte) error {
	var resources struct {
		XMLName xml.Name `xml:"Resource"`
		Rules   *struct {
			Items []resourceRule `xml:"Rc"`
		} `xml:"Rcs"`
		DNS struct {
			Data    string `xml:"data,attr"`
			Servers string `xml:"dnsserver,attr"`
		} `xml:"Dns"`
	}
	if err := xml.Unmarshal(data, &resources); err != nil {
		return err
	}
	if resources.Rules == nil {
		return errors.New("missing EasyConnect resource list")
	}
	c.ipResources = nil
	for _, rule := range resources.Rules.Items {
		if rule.Type != "1" && rule.Type != "2" {
			continue
		}
		protocol := map[string]string{"-1": "all", "0": "tcp", "1": "udp"}[rule.Protocol]
		hosts, ports := strings.Split(rule.Hosts, ";"), strings.Split(rule.Ports, ";")
		if protocol == "" || len(hosts) != len(ports) {
			continue
		}
		for i, host := range hosts {
			if r, ok := ipRule(host, ports[i], protocol); ok {
				c.ipResources = append(c.ipResources, r)
			}
		}
	}
	c.dnsResource = make(map[string][]net.IP)
	for _, entry := range strings.Split(resources.DNS.Data, ";") {
		parts := strings.Split(entry, ":")
		if len(parts) != 3 {
			continue
		}
		if ip := net.ParseIP(parts[2]).To4(); ip != nil {
			name := strings.ToLower(strings.TrimSuffix(parts[1], "."))
			c.dnsResource[name] = append(c.dnsResource[name], ip)
		}
	}
	c.dnsServer = ""
	for _, server := range strings.Split(resources.DNS.Servers, ";") {
		if ip := net.ParseIP(server).To4(); ip != nil && !ip.IsUnspecified() {
			c.dnsServer = server
			break
		}
	}
	return nil
}

// Synlink uses EasyConnect's IP grants only. A domain entry alone doesn't
// authorize sending its resolved IP to the L3 tunnel.
func ipRule(host, ports, protocol string) (route.Resource, bool) {
	r := route.Resource{Protocol: protocol}
	low, high, ok := strings.Cut(ports, "~")
	if !ok {
		return r, false
	}
	start, end, span := strings.Cut(host, "~")
	if !span {
		if _, authority, found := strings.Cut(host, "//"); found {
			host = authority
		}
		host, _, _ = strings.Cut(host, "/")
		if h, p, err := net.SplitHostPort(host); err == nil {
			host, low, high = h, p, p
		}
		start, end = host, host
	}
	r.IPMin, r.IPMax = net.ParseIP(start).To4(), net.ParseIP(end).To4()
	if r.IPMin == nil || r.IPMax == nil {
		return r, false
	}
	ok = r.SetPorts(low, high)
	return r, ok
}
