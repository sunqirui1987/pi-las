// 本文件验证 LAS 结果的凭证隔离，具体输出格式由各场景测试。
package las

import (
	"encoding/json"
	"testing"
)

// TestResultCredentials 拒绝通过扩展字段或转义泄露凭证。
func TestResultCredentials(t *testing.T) {
	keys := Credentials{APIKey: "fixture-secret"}
	for _, raw := range []string{
		`{"key":"fixture-\u0073ecret"}`,
		`{"data":[{"ark_api_key":"x"}]}`,
		`{"url":"https://example.test/media?key=fixture-secret"}`,
		`{"inputs":[{"uri":"https://example.test/test_data/clips/clip.mp4\u003ftoken=temporary"}]}`,
	} {
		if checkData(json.RawMessage(raw), keys, true) {
			t.Fatal("结果不得包含凭证")
		}
	}
}
