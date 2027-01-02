// 本文件逐项核对物品标注错误和空窗的业务语义。
package objectrecognition

import (
	"strings"
	"testing"
)

func TestObjectContract(t *testing.T) {
	const valid = `{"objects":[{"category":"笔","instances":[{"id":"obj_001","name":"笔","description":"橙色","interactions":[{"start":0,"end":8,"arm":"unknown","evidence":"捏住"}]}]}]}`
	duration := 8.0
	for _, test := range []struct{ old, new, reason string }{
		{"", "", ""},
		{`"objects"`, `"items"`, "structure"},
		{`"category":"笔"`, `"category":""`, "category"},
		{"obj_001", "obj_1", "id"},
		{"橙色", "", "instance"},
		{`"end":8`, `"end":8.01`, "time"},
		{"捏住", "", "evidence"},
		{"unknown", "right", "arm"},
	} {
		reason := validateObjects([]byte(strings.Replace(valid, test.old, test.new, 1)), &input{}, &duration)
		if strings.TrimPrefix(reason, "invalid_annotation_") != test.reason {
			t.Errorf("%s: %s", test.reason, reason)
		}
	}
	if validateObjects([]byte(`{"objects":[]}`), &input{}, &duration) != "" {
		t.Fatal("空窗应保留空数组")
	}
}
