// Package profiles generates local proxy profiles. Only the VPN gateway's
// resource policy can select traffic for the tunnel inside Synlink.
package profiles

import (
	"embed"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"golang.org/x/net/publicsuffix"
)

//go:embed *.tmpl
var files embed.FS

var templates = template.Must(template.New("").Funcs(template.FuncMap{
	"domains": func(prefix string, names []string) (string, error) {
		values := make([]string, len(names))
		for i, name := range names {
			values[i] = prefix + name
		}
		b, err := json.Marshal(values)
		return string(b), err
	},
}).ParseFS(files, "*.tmpl"))

type rules struct {
	Direct   []string // exact hosts, evaluated first
	Suffixes []string
}

func rulesFor(server string) rules {
	r := rules{Suffixes: []string{
		// Journal databases and digital libraries.
		"cnki.net", "wanfangdata.com.cn", "cqvip.com", "duxiu.com",
		"nstl.gov.cn", "pubscholar.cn", "ncpssd.cn", "nstrs.cn", "ckcest.cn", "nlc.cn",
		"chinaxiv.org", "gooa.las.ac.cn", "coaj.cn", "sciopen.com",
		"chinaip.cnipa.gov.cn", "cssci.nju.edu.cn", "xueshu.baidu.com",
		"ieeexplore.ieee.org", "dl.acm.org", "sciencedirect.com",
		"link.springer.com", "onlinelibrary.wiley.com", "webofscience.com",
		// Course platforms.
		"smartedu.cn", "icourses.cn", "icourse163.org", "xuetangx.com",
		"changjiang.yuketang.cn", "zhihuishu.com", "xueyinonline.com", "chaoxing.com", "le.ouchn.cn",
	}}
	host := strings.ToLower(server)
	if _, err := netip.ParseAddr(host); err == nil {
		return r // IP destinations already go direct.
	}
	r.Direct = []string{host}
	suffix, icann := publicsuffix.PublicSuffix(host)
	if !icann || (suffix != "edu.cn" && suffix != "edu") {
		return r
	}
	campus, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return r
	}
	for _, label := range []string{"auth", "authserver", "cas", "login", "sso"} {
		if name := label + "." + campus; name != host {
			r.Direct = append(r.Direct, name)
		}
	}
	r.Suffixes = append([]string{campus}, r.Suffixes...)
	return r
}

// Render returns the same client files for a native save dialog or the CLI.
func Render(server string) (map[string]string, error) {
	r := rulesFor(server)
	files := make(map[string]string)
	for _, profile := range templates.Templates() {
		var data strings.Builder
		if err := profile.Execute(&data, r); err != nil {
			return nil, err
		}
		files[strings.TrimSuffix(profile.Name(), ".tmpl")] = data.String()
	}
	return files, nil
}

// Write replaces generated profiles without following existing file symlinks
// or exposing partially rendered files to clients watching the directory.
func Write(dir, server string) error {
	files, err := Render(server)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for name, data := range files {
		f, err := os.CreateTemp(dir, ".profile-*")
		if err != nil {
			return err
		}
		_, err = f.WriteString(data)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(f.Name(), filepath.Join(dir, name))
		}
		if err != nil {
			os.Remove(f.Name())
			return err
		}
	}
	return nil
}
