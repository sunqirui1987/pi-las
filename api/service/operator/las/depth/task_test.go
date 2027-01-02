// 本文件核对发布示例和场景结算使用的同一份回执契约。
package depth

import (
	"encoding/json"
	"testing"
)

// TestExampleResult 验证发布示例可通过结果校验，缺少必要字段时拒绝结算。
func TestExampleResult(t *testing.T) {
	if !validResult(Definition().ExampleOutput) || validResult(json.RawMessage(`{}`)) {
		t.Fatal("示例输出或空对象处理错误")
	}
}

// TestDepthResultContract 防止任务结算时接受无法投影的帧数或相对路径。
func TestDepthResultContract(t *testing.T) {
	for _, raw := range []string{
		`{"frame_count":0,"artifacts":[{"name":"valid.npy","url":"https://example.test/video"}]}`,
		`{"artifacts":[{"name":"../other.npy","url":"https://example.test/video"}]}`,
		`{"artifacts":[{"name":"dir/  ","url":"https://example.test/video"}]}`,
	} {
		_, err := projectResult("so101_front", []byte(raw))
		if err == nil || validResult([]byte(raw)) {
			t.Error("接受了无效深度结果", raw)
		}
	}
}
