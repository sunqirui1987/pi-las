// 本文件核对模型回复与工作流投影使用同一份 JSON 及时间契约。
package embodiedcaption

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSummaryRequiresOneObject(t *testing.T) {
	for _, raw := range []string{`{"Objects":[]}`, `{"segments":[{"start":0,"Start":1}]}`, `{"objects":[],"objects":[]}`, `{"segments":[{"start":0,"start":1}]}`, `{"objects":[]}{}`, `"{}"`, `[]`, "说明 {}", "```json\n{}\n```"} {
		var summary json.RawMessage
		if DecodeSummary(raw, &summary) {
			t.Errorf("接受了不合契约的回复 %q", raw)
		}
	}
}

func TestPromptWindow(t *testing.T) {
	for _, test := range []struct {
		start, end float64
		want       string
	}{
		{0, 8, "0 <= start < end <= 8，"},
		{0, 23.0 / 3, "0 <= start < end <= 7.66，"},
		{1.001, 1.002, "1.001 <= start < end <= 1.002，"},
	} {
		prompt := instructionsForInput(Input{Start: test.start, End: &test.end, Query: "extra"}, "scene", "context", "format")
		if !strings.Contains(prompt, test.want) || strings.Index(prompt, "format") <= strings.Index(prompt, "context") || strings.Index(prompt, test.want) < strings.Index(prompt, "format") {
			t.Error("场景末尾缺少明确的时间边界", test.want)
		}
	}
}
