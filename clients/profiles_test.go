package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCampusRules(t *testing.T) {
	for host, campus := range map[string]string{
		"VPN.North.ZJU.edu.cn":       "zju.edu.cn",
		"workway.shutcm.edu.cn":      "shutcm.edu.cn",
		"vpn.example.edu":            "example.edu",
		"edu.cn":                     "",
		"vpn.example.com":            "",
		"vpn.zju.edu.cn.example.org": "",
		"localhost":                  "",
		"192.0.2.1":                  "",
	} {
		r := rulesFor(host)
		if campus == "" {
			if !slices.Equal(r.Suffixes, rulesFor("192.0.2.1").Suffixes) {
				t.Errorf("inferred a campus for %s: %v", host, r.Suffixes)
			}
		} else if r.Suffixes[0] != campus || !slices.Contains(r.Direct, "sso."+campus) || r.Direct[0] != strings.ToLower(host) {
			t.Errorf("unexpected rules for %s: %+v", host, r)
		}
	}
}

func TestGeneratedProfiles(t *testing.T) {
	dir := t.TempDir()
	for _, host := range []string{"vpn.campus.edu.cn", "192.0.2.1"} {
		if err := Write(dir, host); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"mihomo.yaml", "v2ray.json", "xray.json", "sing-box.json", "surge.conf", "shadowrocket.conf", "quantumult-x.conf"} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Ext(name) == ".json" && !json.Valid(data) {
				t.Errorf("invalid JSON in %s", name)
			}
			body := string(data)
			for _, site := range []string{"cnki.net", "wanfangdata.com.cn", "chaoxing.com", "icourse163.org"} {
				if strings.Count(body, site) != 1 {
					t.Errorf("%s: expected one rule for %s", name, site)
				}
			}
			if host == "192.0.2.1" {
				if strings.Contains(body, "campus.edu.cn") {
					t.Errorf("%s retained the previous campus", name)
				}
				continue
			}
			campus := strings.LastIndex(body, "campus.edu.cn")
			for _, direct := range []string{host, "cas.campus.edu.cn", "sso.campus.edu.cn"} {
				if i := strings.Index(body, direct); i < 0 || i+len(direct) > campus {
					t.Errorf("%s: missing exception for %s before campus rule", name, direct)
				}
			}
		}
	}
}
