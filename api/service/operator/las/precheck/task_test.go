// 本文件核对发布示例和场景结算使用的同一份回执契约。
package precheck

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

// TestIncompleteReport 检查项不完整时，独立任务与共享标注必须同时拒绝。
func TestIncompleteReport(t *testing.T) {
	for _, raw := range []string{
		`{"preset_checks":[null]}`, `{"preset_checks":[{"type":"video_basic_v2","items":[]}]}`,
		`{"preset_checks":[{"type":"video_basic_v2","items":[{"name":"blackScreen"}]}]}`,
		`{"preset_checks":[{"type":"video_basic_v2","items":[{"status":"passed"}]}]}`,
	} {
		_, err := projectResult("so101_front", []byte(raw))
		if err == nil || validResult([]byte(raw)) {
			t.Error("接受了缺失检查项的报告", raw)
		}
	}
}
