package atrust

import (
	"encoding/json"
	"net"
	"strings"

	"synlink/internal/route"
)

type clientResource struct {
	Data struct {
		AppList struct {
			Data struct {
				AppInfo []struct {
					Apps []resourceApp
				}

				Config struct {
					NodeGroupConf struct {
						MajorNodeGroup struct {
							ID string
						}
						NodeGroupList []struct {
							AddressInfo []struct {
								Address string
								Type    string
							}
							ID string
						}
					}
				}
			}
		}

		SDPPolicy struct {
			Data struct {
				ClientOption struct {
					DNSOption struct {
						FirstDNS  string
						SecondDNS string
					}

					DNSOptionV2 struct {
						FirstDNS  string
						SecondDNS string
					}
				}
			}
		}
	}
}

type resourceApp struct {
	ID              string
	NodeGroupID     string
	AccessModel     string
	EnableTCPPrefL3 bool
	AddrPretend     any `json:"addrPretend"`
	AddressList     []resourceAddress
}

type resourceAddress struct {
	Protocol string
	Port     string
	Host     string
	IP       []string
}

func resourceAddrPretend(value any) bool {
	if value, ok := value.(bool); ok {
		return value
	}
	return true
}

func (c *Client) parseResource(resource []byte) error {
	var policy clientResource
	err := json.Unmarshal(resource, &policy)
	if err != nil {
		return err
	}

	var ips []route.Resource
	c.domainResources = make(route.Domains)
	c.dnsResource = make(map[string][]net.IP)
	for _, group := range policy.Data.AppList.Data.AppInfo {
		for _, app := range group.Apps {
			if app.AccessModel != "L3VPN" {
				continue
			}
			for _, addr := range app.AddressList {
				rule, ok := app.rule(addr)
				if !ok {
					continue
				}
				if rule.IPMin != nil {
					ips = append(ips, rule)
					continue
				}
				domain := normalizePolicyDomain(addr.Host)
				if domain == "" {
					continue
				}
				c.domainResources[domain] = append(c.domainResources[domain], rule)
				for _, raw := range addr.IP {
					if ip := net.ParseIP(raw).To4(); ip != nil {
						c.dnsResource[domain] = append(c.dnsResource[domain], ip)
						rule.IPMin, rule.IPMax = ip, ip
						ips = append(ips, rule)
					}
				}
			}
		}
	}
	c.resourceIndex = route.NewIPIndex(ips)

	dnsOption := policy.Data.SDPPolicy.Data.ClientOption.DNSOption
	if dnsOption.FirstDNS == "" {
		dnsOption = policy.Data.SDPPolicy.Data.ClientOption.DNSOptionV2
	}
	c.dnsServer = firstNonEmpty(dnsOption.FirstDNS, dnsOption.SecondDNS)
	c.majorNodeGroup = policy.Data.AppList.Data.Config.NodeGroupConf.MajorNodeGroup.ID
	c.nodeGroups = make(map[string]nodeGroup)
	for _, group := range policy.Data.AppList.Data.Config.NodeGroupConf.NodeGroupList {
		addresses := nodeGroup{}
		for _, addressInfo := range group.AddressInfo {
			address := addressInfo.Address
			if address == "{{sdpcHost}}" {
				address = c.serverAddress
			}
			if !strings.Contains(address, ":") {
				address += ":441"
			}
			switch strings.ToLower(addressInfo.Type) {
			case "wan":
				addresses.WAN = append(addresses.WAN, address)
			case "lan":
				addresses.LAN = append(addresses.LAN, address)
			}
		}
		c.nodeGroups[group.ID] = addresses
	}

	return nil
}

func normalizePolicyDomain(domain string) string {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if strings.HasPrefix(domain, "*.") {
		domain = domain[1:]
	}
	if domain == "." || strings.ContainsAny(domain, "*/: ") {
		return ""
	}
	return domain
}

func (app resourceApp) rule(address resourceAddress) (route.Resource, bool) {
	r := route.Resource{AppID: app.ID, NodeGroupID: app.NodeGroupID, Protocol: address.Protocol, EnableTCPPrefL3: app.EnableTCPPrefL3, AddrPretend: resourceAddrPretend(app.AddrPretend)}
	switch r.Protocol {
	case "tcp", "udp", "all":
	default:
		return r, false
	}
	low, high, span := strings.Cut(address.Port, "-")
	if !span {
		high = low
	}
	if !r.SetPorts(low, high) {
		return r, false
	}

	host := strings.TrimSpace(address.Host)
	if ip := net.ParseIP(host); ip != nil {
		r.IPMin, r.IPMax = ip.To4(), ip.To4()
		return r, r.IPMin != nil
	}
	if strings.Contains(host, "/") {
		_, subnet, err := net.ParseCIDR(host)
		if err != nil || len(subnet.Mask) != net.IPv4len {
			return r, false
		}
		r.IPMin = subnet.IP.To4()
		r.IPMax = make(net.IP, net.IPv4len)
		for i, b := range r.IPMin {
			r.IPMax[i] = b | ^subnet.Mask[i]
		}
		return r, true
	}
	if start, end, ok := strings.Cut(host, "-"); ok {
		// A hyphen in a hostname does not make it an address range.
		if min, max := net.ParseIP(start).To4(), net.ParseIP(end).To4(); min != nil && max != nil {
			r.IPMin, r.IPMax = min, max
		}
	}
	return r, true
}
