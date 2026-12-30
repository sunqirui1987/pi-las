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
	if run(t.Context(), p, false, false) == nil {
		t.Fatal("接受了不存在的配置")
	}
	base := fmt.Sprintf("database_url: %q\n", testdb.IsolatedURL(t))
	if err := os.WriteFile(p, []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	if run(t.Context(), p, false, true) == nil {
		t.Fatal("未拒绝空的管理员配置")
	}
	const admin = "admin:\n  name: demo\n  email: demo@example.com\n  password: demo-test-only-123\n"
	if err := os.WriteFile(p, []byte(base+admin), 0600); err != nil {
		t.Fatal(err)
	}
	if run(t.Context(), p, true, false) == nil {
		t.Fatal("只设置管理员不能在空库建表")
	}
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
		if err := run(t.Context(), p, false, false); (err == nil) != tc.valid {
			t.Fatalf("迁移结果错误: %v", err)
		}
	}
}
