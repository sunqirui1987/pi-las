// 本文件只验证出站策略和取消语义，不建立外部网络连接。
package modelconnection

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"testing"
)

// TestConnectionAddresses 检查模型前缀、媒体协议和混合地址的本地判定。
func TestConnectionAddresses(t *testing.T) {
	for _, value := range []string{
		"https://a.example/v1#x",
		"http://a.example",
		"https://a.example:444",
		"https://a.example/v1/../v2",
		"https://127.0.0.1",
		"https://api.modelink.ai",
		"https://a.example/v1/chat/completions",
	} {
		if _, err := SettingsBaseURL(value); err == nil {
			t.Error("未拒绝无效模型配置", value)
		}
	}
	if u, err := PublicBaseURL(" https://a.example/v1/ "); err != nil || u != "https://a.example/v1" {
		t.Fatal("未规范化合法接口")
	}
	if _, err := PublicBaseURL("bad"); err == nil {
		t.Fatal("接受了非法前缀")
	}
	for _, value := range []string{
		"https://a.example:8443/video",
		"https://short",
		"http://localhost",
		"https://[2001:db8::1]/v",
	} {
		if _, err := MediaHost(value, false); err == nil {
			t.Error("无效媒体地址", value)
		}
	}
	if err := CheckMedia(t.Context(), nil, "https://1.1.1.1/v", false); err != nil {
		t.Fatal(err)
	}
	if err := CheckMedia(t.Context(), nil, "bad", false); err == nil {
		t.Fatal("应在解析前拒绝无效链接")
	}
	mixed := []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("::1")}
	if validateModelAddresses(nil) == nil || !DeniedAddress(validateModelAddresses(mixed)) {
		t.Fatal("空地址或混合地址应拒绝")
	}
	if !errors.Is(NewHTTPClient().CheckRedirect(nil, nil), http.ErrUseLastResponse) {
		t.Fatal("不应跟随重定向")
	}
}

// TestCanceledDial 验证无效配置和回环在建连前失败，取消后不再尝试外部访问。
func TestCanceledDial(t *testing.T) {
	if _, err := dialPublicModel(t.Context(), "tcp", "bad"); err == nil {
		t.Fatal("缺少端口")
	}
	if _, err := dialPublicModel(t.Context(), "tcp", "127.0.0.1:443"); !DeniedAddress(err) {
		t.Fatalf("应拒绝回环: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := dialPublicModel(ctx, "tcp", "1.1.1.1:443"); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未传递")
	}
	if _, err := dialPublicModel(t.Context(), "invalid", "1.1.1.1:443"); err == nil {
		t.Fatal("未知网络应失败")
	}
}
