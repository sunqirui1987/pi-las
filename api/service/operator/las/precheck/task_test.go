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
