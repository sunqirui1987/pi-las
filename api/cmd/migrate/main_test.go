// 本文件通过命令使用的真实配置入口验证迁移与可选初始化。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestMigrationCommand 缺失配置、管理员信息不全时必须失败，合法初始化可重复执行。
func TestMigrationCommand(t *testing.T) {
	p := filepath.Join(t.TempDir(), "migration.yaml")
	if run(t.Context(), p) == nil {
		t.Fatal("接受了不存在的配置")
	}
	base := fmt.Sprintf("database_url: %q\n", testdb.IsolatedURL(t))
	for _, tc := range []struct {
		extra string
		valid bool
	}{
		{"admin:\n  name: demo\n", false},
		{"", true},
		{"admin:\n  name: demo\n  email: demo@example.com\n  password: demo-test-only-123\n", true},
		{"admin:\n  name: demo\n  email: demo@example.com\n  password: changed-test-only-123\n", true},
	} {
		if err := os.WriteFile(p, []byte(base+tc.extra), 0600); err != nil {
			t.Fatal(err)
		}
		if err := run(t.Context(), p); (err == nil) != tc.valid {
			t.Fatalf("迁移结果错误: %v", err)
		}
	}
}
