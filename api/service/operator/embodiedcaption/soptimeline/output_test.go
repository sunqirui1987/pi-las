// 本文件核对候选原文、时间排序与空结果。
package soptimeline

import "testing"

func TestSOPContract(t *testing.T) {
	duration := 8.0
	data := &input{Candidates: []string{"放下笔"}}
	for raw, want := range map[string]string{
		`{"segments":[]}`: "",
		`{"segments":[{"start":1,"end":8,"description":"放下笔"}]}`: "",
		`{"segments":null}`: "invalid_annotation_structure",
		`{"segments":[{"start":1,"end":9,"description":"放下笔"}]}`:                                         "invalid_annotation_time",
		`{"segments":[{"start":1,"end":8,"description":"放下笔。"}]}`:                                        "invalid_annotation_candidate",
		`{"segments":[{"start":1,"end":8,"description":"放下笔"},{"start":0,"end":1,"description":"放下笔"}]}`: "invalid_annotation_order",
	} {
		if got := validateSOP([]byte(raw), data, &duration); got != want {
			t.Errorf("得到 %q，期望 %q", got, want)
		}
	}
}
