package proxy

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synlink/internal/profiles"
)

// Mixed, SOCKS and Shadowsocks listeners can bind both transports on one port.
func listenTCPWithFreeUDPPort(t *testing.T) net.Listener {
	t.Helper()
	for range 20 {
		// Windows may reserve consecutive blocks of ephemeral ports for UDP.
		in, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", 20000+rand.IntN(28000)))
		if err != nil {
			continue
		}
		udp, err := net.ListenPacket("udp4", in.Addr().String())
		if err == nil {
			udp.Close()
			t.Cleanup(func() { in.Close() })
			return in
		}
		in.Close()
	}
	t.Fatal("no available TCP/UDP port")
	return nil
}

// Exercise generated profiles with whichever client cores are on PATH.
func TestClientProfiles(t *testing.T) {
	dir := t.TempDir()
	if err := profiles.Write(dir, "vpn.campus.edu.cn"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, file, port string
		args             []string
	}{
		{"mihomo", "mihomo.yaml", "17890", []string{"-d", ".", "-f"}},
		{"v2ray", "v2ray.json", "17891", []string{"run", "-c"}},
		{"sing-box", "sing-box.json", "17892", []string{"run", "-c"}},
		{"xray", "xray.json", "17893", []string{"run", "-c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile, err := os.ReadFile(filepath.Join(dir, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			path, err := exec.LookPath(tc.name)
			if err != nil {
				t.Skip(err)
			}
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			defer origin.Close()
			proxied := []string{
				"library.campus.edu.cn", "cnki.net", "kns.cnki.net", "mooc.chaoxing.com",
				"graduate.smartedu.cn", "xueshu.baidu.com", "gooa.las.ac.cn", "changjiang.yuketang.cn",
			}
			s := &Server{socks: listener(t), http: listener(t)}
			startWithDial(t, s, func(ctx context.Context, network, addr string) (net.Conn, error) {
				if !slices.Contains(proxied, strings.TrimSuffix(addr, ":80")) {
					return nil, fmt.Errorf("unexpected proxy destination %s", addr)
				}
				return (&net.Dialer{}).DialContext(ctx, network, origin.Listener.Addr().String())
			})

			// Use temporary ports and a private working directory to leave running clients alone.
			in := listenTCPWithFreeUDPPort(t)
			addr := in.Addr().(*net.TCPAddr)
			// Make localhost match both the gateway exception and a suffix.
			config := strings.NewReplacer(tc.port, fmt.Sprint(addr.Port), "11080", fmt.Sprint(s.socks.Addr().(*net.TCPAddr).Port),
				"vpn.campus.edu.cn", "localhost", "zhihuishu.com", "localhost")
			cmd := exec.CommandContext(t.Context(), path, append(tc.args, tc.file)...)
			cmd.Dir = t.TempDir()
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := os.WriteFile(filepath.Join(cmd.Dir, tc.file), []byte(config.Replace(string(profile))), 0600); err != nil {
				t.Fatal(err)
			}
			in.Close()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				cmd.Process.Kill()
				cmd.Wait()
			}()
			tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "socks5", Host: addr.String()})}
			defer tr.CloseIdleConnections()
			client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
			// Some cores accept TCP before they are ready to route SOCKS requests.
			deadline := time.Now().Add(5 * time.Second)
			for {
				res, err := client.Get(origin.URL)
				if err == nil {
					res.Body.Close()
					if res.StatusCode != http.StatusNoContent {
						t.Fatalf("direct request returned %s", res.Status)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal(err)
				}
				time.Sleep(25 * time.Millisecond)
			}
			gateway := strings.Replace(origin.URL, "127.0.0.1", "localhost", 1)
			targets := []string{gateway}
			for _, host := range proxied {
				targets = append(targets, "http://"+host)
			}
			for _, target := range targets {
				res, err := client.Get(target)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != http.StatusNoContent {
					t.Errorf("%s returned %s", target, res.Status)
				}
			}
		})
	}
}
