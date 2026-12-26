// 本文件用隔离的 TLS 服务验证健康探测，不访问真实网络服务。
package operator

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/service/account"
)

// TestConnectionProbe 检查请求、响应约定、禁止跳转及超时。
func TestConnectionProbe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		slow   bool
		ok     bool
	}{
		{name: "200", status: http.StatusOK, ok: true},
		{name: "204", status: http.StatusNoContent, ok: true},
		{name: "unhealthy", status: http.StatusServiceUnavailable},
		{name: "redirect", status: http.StatusTemporaryRedirect},
		{name: "timeout", slow: true},
	} {
		// 每个子测试替换拨号及信任根，不改变正式探测的请求或跳转策略。
		t.Run(tc.name, func(t *testing.T) {
			var requested, redirected atomic.Bool
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/follow" {
					redirected.Store(true)
					w.WriteHeader(http.StatusOK)
					return
				}
				requested.Store(true)
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/quality/healthz" || r.ContentLength != 0 || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("健康探测不应使用其他方法、路径或发送业务数据和凭证")
				}
				if tc.slow {
					<-r.Context().Done()
					return
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/follow")
				}
				w.WriteHeader(tc.status)
			}))
			defer upstream.Close()
			client := newProbeClient()
			transport := client.Transport.(*http.Transport)
			transport.TLSClientConfig = upstream.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			transport.TLSClientConfig.ServerName = "127.0.0.1"
			transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
			}
			if tc.slow {
				client.Timeout = 250 * time.Millisecond
			}
			ctx := auth.WithIdentity(t.Context(), auth.Identity{Subject: "admin", Kind: auth.ConsoleSession, Role: account.PlatformAdmin})
			service := &Registry{probe: client}
			err := service.TestConnection(ctx, ConnectionProbeInput{BaseURL: "https://quality.example.test/quality/"})
			if (err == nil) != tc.ok || !requested.Load() || redirected.Load() {
				t.Fatalf("探测结果与协议不符：%v", err)
			}
			if err != nil && strings.Contains(err.Error(), "quality.example.test") {
				t.Fatal("错误不得回显服务地址")
			}
		})
	}
}

// TestProbeAddresses 验证包括映射地址、混合解析在内的所有结果都受策略约束。
func TestProbeAddresses(t *testing.T) {
	public := netip.MustParseAddr("1.1.1.1")
	if err := validateProbeAddresses([]netip.Addr{public, netip.MustParseAddr("2606:4700:4700::1111")}); err != nil {
		t.Fatal(err)
	}
	if validateProbeAddresses(nil) == nil {
		t.Fatal("不应接受空解析")
	}
	for _, address := range []string{"127.0.0.1", "192.168.1.1", "100.64.0.1", "169.254.169.254", "::ffff:10.0.0.1", "::1", "fc00::1", "2002::1"} {
		if validateProbeAddresses([]netip.Addr{public, netip.MustParseAddr(address)}) == nil {
			t.Errorf("不应接受含非公网地址 %s 的混合解析", address)
		}
	}
}
