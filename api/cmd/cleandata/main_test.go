package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalTarget(t *testing.T) {
	for _, dsn := range []string{"postgres://example.test/db", "postgres://127.0.0.1,example.test/db", "postgres://localhost/db?host=example.test", "postgres://localhost/db?port=invalid"} {
		if _, err := localTarget(dsn); err == nil {
			t.Fatal("接受了不安全的开发库目标")
		}
	}
}

func TestCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("database_url: postgres://user:secret@127.0.0.1:5432/sample\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"", "\n", "y\n", "cleandata", "cleandata extra\n"} {
		var output bytes.Buffer
		err := run(path, strings.NewReader(input), &output)
		if err == nil || !strings.Contains(err.Error(), "取消") || strings.Contains(output.String(), "secret") || !strings.Contains(output.String(), "5432/sample") {
			t.Fatal("确认前不应连接、清理或输出密码", err)
		}
	}
}
