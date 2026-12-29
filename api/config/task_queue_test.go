// 本文件验证网关接受缺省并发并拒绝无效的 YAML 值。
package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadTaskConcurrency 验证实际启动配置的缺省值、显式并发和非法设置。
func TestLoadTaskConcurrency(t *testing.T) {
	const base = "database_url: postgres://fixture/test\n"
	for _, item := range []struct {
		name  string
		extra string
		want  int
	}{
		{name: "omitted", want: 8},
		{name: "single", extra: "task_queue: {concurrency: 1}", want: 1},
		{name: "max", extra: "task_queue: {concurrency: 64}", want: 64},
		{name: "zero", extra: "task_queue: {concurrency: 0}"},
		{name: "negative", extra: "task_queue: {concurrency: -1}"},
		{name: "too_many", extra: "task_queue: {concurrency: 65}"},
		{name: "fractional", extra: "task_queue: {concurrency: 1.5}"},
		{name: "unknown_field", extra: "task_queue: {workers: 8}"},
	} {
		t.Run(item.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(base+item.extra), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := Load(path)
			if item.want == 0 {
				if err == nil {
					t.Fatal("无效并发数不能启动网关")
				}
				return
			}
			if err != nil || result.TaskConcurrency != item.want {
				t.Fatalf("并发应为 %d，实际 %d：%v", item.want, result.TaskConcurrency, err)
			}
		})
	}
}
