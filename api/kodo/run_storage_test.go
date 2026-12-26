// 本文件验证运行尝试目录只能由固定 TARGET 和服务端标识生成。
package kodo

import "testing"

// TestAttemptLocation 限制正式和测试阶段只能写入 TARGET 的隔离 _runs 子树。
func TestAttemptLocation(t *testing.T) {
	root := Location{ConnectionID: "result", Bucket: "bucket", Prefix: "root/"}
	location, err := AttemptLocation(root, "out_0123456789abcdef0123456789abcdef", "lease_0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	want := "root/_runs/out_0123456789abcdef0123456789abcdef/lease_0123456789abcdef0123456789abcdef/"
	if location.Prefix != want {
		t.Fatalf("暂存目录不匹配: %s", location.Prefix)
	}
	invalid := []struct {
		output  string
		attempt string
	}{
		{output: "req_0123456789abcdef0123456789abcdef", attempt: "lease_0123456789abcdef0123456789abcdef"},
		{output: "out_../../escape", attempt: "lease_0123456789abcdef0123456789abcdef"},
		{output: "out_0123456789abcdef0123456789abcdef", attempt: "attempt_bad"},
	}
	for _, input := range invalid {
		if _, err := AttemptLocation(root, input.output, input.attempt); err == nil {
			t.Fatal("无效运行标识未被拒绝")
		}
	}
}
