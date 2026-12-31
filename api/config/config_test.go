// 本文件验证网关配置文件的边界、原点策略与错误脱敏。
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGatewayConfig 校验部署原点必须明确，错误不能回显连接串或配置内容。
func TestGatewayConfig(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir); err == nil {
		t.Fatal("不能将目录作为配置")
	}
	path := filepath.Join(dir, "gateway.yaml")
	const base = "database_url: postgres://private-fixture/db\n"
	for _, tc := range []struct {
		name       string
		content    string
		wantOrigin string
	}{
		{"loopback", base, "http://127.0.0.1:3000"},
		{"public", base + "listen_address: ':8181'\nconsole_origin: https://console.example.org", "https://console.example.org"},
		{"dynamic", base + "console_origin: same-origin", "same-origin"},
		{"ros_docker", base + "ros2: {runtime: docker, domain_id: 84}", "http://127.0.0.1:3000"},
		{"ros_command", base + "ros2: {runtime: private-fixture}", ""},
		{"ros_domain", base + "ros2: {domain_id: 102}", ""},
		{"ros_unknown", base + "ros2: {image: private-fixture}", ""},
		{"missing_database", "database_url: '  '", ""},
		{"too_large", base + strings.Repeat(" ", maxConfigBytes), ""},
		{"second_document", base + "---\n" + base, ""},
		{"invalid_listener", base + "listen_address: private-fixture", ""},
		{"missing_origin", base + "listen_address: ':8181'", ""},
		{"credentials", base + "console_origin: https://private-fixture@example.org", ""},
		{"path", base + "console_origin: https://example.org/private-fixture", ""},
		{"cleartext", base + "console_origin: http://example.org", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if tc.wantOrigin != "" {
				if err != nil || cfg.ConsoleOrigin != tc.wantOrigin {
					t.Fatal("合法原点未生效")
				}
				return
			}
			if err == nil || cfg != (Config{}) || strings.Contains(err.Error(), "private-fixture") {
				t.Fatal("无效配置未被拒绝或泄露了配置内容")
			}
		})
	}
}
