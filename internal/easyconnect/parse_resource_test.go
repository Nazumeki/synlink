package easyconnect

import "testing"

func TestGatewayResources(t *testing.T) {
	data := []byte(`<Resource><Rcs>
 <Rc type="1" proto="0" host="www.example.org;10.1.1.1~10.1.1.10;https://10.2.0.1:8443/" port="443~443;80~443;0~65535"/>
 <Rc type="2" proto="1" host="10.0.0.53" port="53~53"/>
 <Rc/><Rc type="1" proto="-1" host="10.0.0.1" port="65537~65538"/>
 </Rcs><Dns data="0:Host.Example.org:10.1.1.8" dnsserver="0.0.0.0;10.0.0.53"/></Resource>`)
	c := new(Client)
	if err := c.parseResources(data); err != nil {
		t.Fatal(err)
	}
	rules := c.ipResources
	if len(rules) != 3 || rules[0].IPMax.String() != "10.1.1.10" || rules[1].PortMin != 8443 || rules[2].Protocol != "udp" {
		t.Fatalf("unexpected IP grants: %+v", rules)
	}
	if c.dnsServer != "10.0.0.53" || c.dnsResource["host.example.org"][0].String() != "10.1.1.8" {
		t.Fatal("missing gateway DNS")
	}
}
