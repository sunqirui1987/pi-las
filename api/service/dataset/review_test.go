// 本文件检查人工修订不能丢失物品实例、交互证据和时间轴语义。
package dataset

import (
	"os"
	"strings"
	"testing"
)

// TestCorrectionFormats 以真实物品识别示例构造无效修订，另验证文本和动作类型边界。
func TestCorrectionFormats(t *testing.T) {
	data, err := os.ReadFile("../operator/embodiedcaption/objectrecognition/examples/output.json")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	original := Annotation{Text: source}
	if err := validateCorrection(original, source, 6); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"obj_001", "item1"},
		{"right_arm", "third_arm"},
		{`"end": 6`, `"end": 7`},
		{`"category": "垃圾桶"`, `"category": ""`},
		{"objects", "removed"},
		{"interactions", "removed"},
	} {
		if validateCorrection(original, strings.Replace(source, change[0], change[1], 1), 6) == nil {
			t.Errorf("未拒绝错误字段 %s", change[0])
		}
	}
	for _, tc := range []struct {
		before, after string
		valid         bool
	}{
		{"原文", "校订", true},
		{"原文", "", false},
		{"原文", "x\x00", false},
		{"[]", "{}", false},
		{"[]", "[1]", true},
		{"[]", "[", false},
		{`{"segments":[]}`, `{}`, false},
		{`{"segments":[]}`, `{"segments":[{"start":0,"end":1,"description":""}]}`, false},
		{`{"task_description":"任务","segments":[]}`, `{"segments":[]}`, false},
	} {
		if err := validateCorrection(Annotation{Text: tc.before}, tc.after, 1); (err == nil) != tc.valid {
			t.Errorf("修订判定错误 %q", tc.after)
		}
	}
}
