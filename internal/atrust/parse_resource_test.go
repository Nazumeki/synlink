package atrust

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"

	"synlink/internal/route"
)

func TestDomainWithoutAppIDUsesMatchingTCPGrant(t *testing.T) {
	// A domain entry also creates an IP rule for each advertised DNS record.
	// That incomplete rule must not shadow the gateway's application grant.
	policy := []byte(`{"data":{"appList":{"data":{"appInfo":[{"apps":[
		{"ID":"web","NodeGroupID":"web-group","AccessModel":"L3VPN","AddressList":[
			{"Host":"192.0.2.1","Port":"443","Protocol":"tcp"}]},
		{"ID":"packet","EnableTCPPrefL3":true,"AccessModel":"L3VPN","AddressList":[
			{"Host":"192.0.2.1","Port":"443-444","Protocol":"tcp"}]},
		{"NodeGroupID":"other","AccessModel":"L3VPN","AddressList":[
			{"Host":"campus.example","Port":"443-445","Protocol":"tcp","IP":["192.0.2.1"]}]}
	]}]}}}}`)
	c := new(Client)
	if err := c.parseResource(policy); err != nil {
		t.Fatal(err)
	}
	cfg := c.Routes()
	webGrant := errors.New("web grant selected")
	cfg.Tunnel = func(_ context.Context, addr *net.TCPAddr, domain string, r route.Resource) (net.Conn, error) {
		if addr.String() != "192.0.2.1:443" || domain != "" || r.AppID != "web" || r.NodeGroupID != "web-group" {
			t.Fatalf("wrong tunnel destination %s, domain %q, grant %+v", addr, domain, r)
		}
		return nil, webGrant
	}
	d := route.New(nil, cfg)
	defer d.Close()
	for _, target := range []string{"campus.example:443", "192.0.2.1:443"} {
		if _, err := d.Dial(t.Context(), "tcp", target); !errors.Is(err, webGrant) {
			t.Errorf("%s did not use the web grant: %v", target, err)
		}
	}
	for _, target := range []string{"campus.example:444", "campus.example:445"} {
		if _, err := d.Dial(t.Context(), "tcp", target); !errors.Is(err, route.ErrResourceNotFound) {
			t.Errorf("%s without a TCP grant: %v", target, err)
		}
	}
}

func TestParseResourcePreservesMultipleRulesForDomain(t *testing.T) {
	var policy clientResource
	appInfo := struct{ Apps []resourceApp }{}
	for _, rule := range []struct{ id, group, port string }{
		{id: "https-app", group: "https-group", port: "443"},
		{id: "http-app", group: "http-group", port: "80"},
	} {
		var app resourceApp
		app.ID, app.NodeGroupID, app.AccessModel = rule.id, rule.group, "L3VPN"
		app.AddressList = append(app.AddressList, resourceAddress{Protocol: "tcp", Port: rule.port, Host: "www.cnki.net"})
		appInfo.Apps = append(appInfo.Apps, app)
	}
	policy.Data.AppList.Data.AppInfo = append(policy.Data.AppList.Data.AppInfo, appInfo)
	resource, err := json.Marshal(policy)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	c := &Client{}
	if err := c.parseResource(resource); err != nil {
		t.Fatalf("parseResource() error = %v", err)
	}

	rules := c.domainResources["www.cnki.net"]
	if len(rules) != 2 {
		t.Fatalf("domain rules = %#v, want 2 rules", rules)
	}
	if got, ok := c.domainResources.Match("www.cnki.net", "tcp", 443); !ok || got.AppID != "https-app" || got.NodeGroupID != "https-group" {
		t.Fatalf("443 rule = (%#v, %v), want https app metadata", got, ok)
	}
	if got, ok := c.domainResources.Match("www.cnki.net", "tcp", 80); !ok || got.AppID != "http-app" || got.NodeGroupID != "http-group" {
		t.Fatalf("80 rule = (%#v, %v), want http app metadata", got, ok)
	}
}

func TestParseResourcePreservesAddrPretendForDomain(t *testing.T) {
	policy := []byte(`{"data":{"appList":{"data":{"appInfo":[{"apps":[{"ID":"tcp-app","NodeGroupID":"tcp-group","AccessModel":"L3VPN","addrPretend":true,"AddressList":[{"Protocol":"tcp","Port":"80","Host":"speedtest.zju.edu.cn"}]}]}]}}}}`)
	c := &Client{}
	if err := c.parseResource(policy); err != nil {
		t.Fatalf("parseResource() error = %v", err)
	}

	resource, ok := c.domainResources.Match("speedtest.zju.edu.cn", "tcp", 80)
	if !ok || !resource.AddrPretend {
		t.Fatalf("domain resource = (%#v, %t), want AddrPretend", resource, ok)
	}
}

func TestParseResourceAddrPretendDefaultsTrueAndOnlyAcceptsBool(t *testing.T) {
	for _, test := range []struct {
		name  string
		field string
		want  bool
	}{
		{name: "absent", want: true},
		{name: "null is ignored", field: `,"addrPretend":null`, want: true},
		{name: "explicit true", field: `,"addrPretend":true`, want: true},
		{name: "explicit false", field: `,"addrPretend":false`, want: false},
		{name: "zero number is ignored", field: `,"addrPretend":0`, want: true},
		{name: "nonzero number is ignored", field: `,"addrPretend":1`, want: true},
		{name: "string is ignored", field: `,"addrPretend":"false"`, want: true},
		{name: "object is ignored", field: `,"addrPretend":{}`, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			policy := []byte(`{"data":{"appList":{"data":{"appInfo":[{"apps":[{"ID":"app","AccessModel":"L3VPN"` + test.field + `,"AddressList":[{"Protocol":"tcp","Port":"80","Host":"example.com"}]}]}]}}}}`)
			c := &Client{}
			if err := c.parseResource(policy); err != nil {
				t.Fatalf("parseResource() error = %v", err)
			}
			resource, ok := c.domainResources.Match("example.com", "tcp", 80)
			if !ok || resource.AddrPretend != test.want {
				t.Fatalf("AddrPretend = (%t, %t), want %t", resource.AddrPretend, ok, test.want)
			}
		})
	}
}

func TestParseResourceDoesNotOverrideTCPTunnelZeroRTT(t *testing.T) {
	c := &Client{tcpTunnelZeroRTT: true}
	policy := []byte(`{"data":{"sdpPolicy":{"data":{"clientOption":{"tun0rtt":{"enable":false}}}}}}`)
	if err := c.parseResource(policy); err != nil {
		t.Fatalf("parseResource() error = %v", err)
	}
	if !c.tcpTunnelZeroRTT {
		t.Fatal("SDP tunnel pool policy overrode the manifest zero-RTT capability")
	}
}

func TestParseResourcePreservesTCPPrefL3ForDomainAndResolvedIP(t *testing.T) {
	var policy clientResource
	policy.Data.AppList.Data.AppInfo = append(policy.Data.AppList.Data.AppInfo, struct{ Apps []resourceApp }{
		Apps: []resourceApp{{
			ID: "l3-app", NodeGroupID: "l3-group", AccessModel: "L3VPN", EnableTCPPrefL3: true,
			AddressList: []resourceAddress{{Protocol: "tcp", Port: "443", Host: "internal.example", IP: []string{"10.0.0.42"}}},
		}},
	})
	resource, err := json.Marshal(policy)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	c := &Client{}
	if err := c.parseResource(resource); err != nil {
		t.Fatalf("parseResource() error = %v", err)
	}
	domainResource, ok := c.domainResources.Match("internal.example", "tcp", 443)
	if !ok || !domainResource.EnableTCPPrefL3 {
		t.Fatalf("domain resource = (%#v, %t), want TCP-prefers-L3", domainResource, ok)
	}
	ipResource, ok := c.resourceIndex.Match(net.ParseIP("10.0.0.42"), "tcp", 443)
	if !ok || !ipResource.EnableTCPPrefL3 || ipResource.AppID != "l3-app" {
		t.Fatalf("resolved IP resource = (%#v, %t), want l3-app TCP-prefers-L3", ipResource, ok)
	}
}

func TestParseResourceIgnoresUnsupportedAccessModel(t *testing.T) {
	var policy clientResource
	policy.Data.AppList.Data.AppInfo = append(policy.Data.AppList.Data.AppInfo, struct{ Apps []resourceApp }{
		Apps: []resourceApp{{
			ID: "web-app", AccessModel: "WEB", AddressList: []resourceAddress{{Protocol: "tcp", Port: "443", Host: "10.0.0.42"}},
		}},
	})
	resource, err := json.Marshal(policy)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	c := &Client{}
	if err := c.parseResource(resource); err != nil {
		t.Fatalf("parseResource() error = %v", err)
	}
	if _, ok := c.resourceIndex.Match(net.ParseIP("10.0.0.42"), "tcp", 443); ok {
		t.Fatal("unsupported access model unexpectedly became an L3VPN resource")
	}
}

func TestNormalizePolicyDomainPreservesWildcardBoundary(t *testing.T) {
	if got := normalizePolicyDomain("*.example.com"); got != ".example.com" {
		t.Fatalf("wildcard domain = %q", got)
	}
	if got := normalizePolicyDomain("api.*.example.com"); got != "" {
		t.Fatalf("unsupported wildcard domain = %q, want empty", got)
	}
}

func TestResourceRangesAndDomainRouting(t *testing.T) {
	var policy clientResource
	app := resourceApp{ID: "service", AccessModel: "L3VPN", AddressList: []resourceAddress{
		{Protocol: "tcp", Port: "80-443", Host: "10.1.2.7/24"},
		{Protocol: "udp", Port: "53", Host: "192.0.2.1-192.0.2.5"},
		{Protocol: "tcp", Port: "80", Host: "My-Host.EXAMPLE.", IP: []string{"10.2.0.1"}},
		{Protocol: "tcp", Port: "65536", Host: "10.2.0.2"},
		{Protocol: "tcp", Port: "70-60", Host: "10.2.0.3"},
	}}
	policy.Data.AppList.Data.AppInfo = append(policy.Data.AppList.Data.AppInfo, struct{ Apps []resourceApp }{[]resourceApp{app}})
	raw, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	c := new(Client)
	if err := c.parseResource(raw); err != nil {
		t.Fatal(err)
	}
	cfg := c.Routes()
	if len(cfg.Domains["my-host.example"]) != 1 || len(cfg.Hosts["my-host.example"]) != 1 {
		t.Fatal("missing normalized hostname")
	}
	for _, tc := range []struct {
		ip, network string
		port        int
		want        bool
	}{
		{"10.1.2.0", "tcp", 80, true}, {"10.1.2.255", "tcp", 443, true}, {"10.1.3.0", "tcp", 80, false},
		{"192.0.2.5", "udp", 53, true}, {"192.0.2.6", "udp", 53, false}, {"10.2.0.1", "tcp", 80, true},
		{"10.2.0.2", "tcp", 65536, false}, {"10.2.0.3", "tcp", 65, false},
	} {
		if _, ok := cfg.IPs.Match(net.ParseIP(tc.ip), tc.network, tc.port); ok != tc.want {
			t.Errorf("%+v matched %t", tc, ok)
		}
	}
}
