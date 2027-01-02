// 本文件验证视频级声明、时序证据和统计输入边界，不请求模型。
package annotationquality

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// TestVideoLabels 仅在有评判规则且含已知标签时提取标注声称的结果。
func TestVideoLabels(t *testing.T) {
	for _, tc := range []struct {
		label        string
		valid, claim bool
	}{
		{`"succeeded"`, true, true},
		{`"failed"`, true, false},
		{`true`, true, true},
		{`"通过"`, true, true},
		{`"未知"`, false, false},
		{`42`, false, false},
	} {
		raw := sample(videoTemplate, `{"audit_rule":"已夹起","annotation":{"task":{"caption":"取物","label":`+tc.label+`}},"options":{"annotation_label_map":{"通过":true},"review_mode":"strict"}}`)
		p, err := prepare(raw)
		if (err == nil) != tc.valid {
			t.Errorf("标签判定不符 %s", tc.label)
		}
		if tc.valid && (p == nil || p.Claim == nil || *p.Claim != tc.claim || p.Goal != "取物" || p.FPS != 4) {
			t.Fatal("视频结论解析错误")
		}
	}
	for _, invalidInput := range []string{
		`{"annotation":{"description":1}}`,
		`{"annotation":{"task":"提取"}}`,
		`{"annotation":{"label":true}}`,
		`{"annotation":{}}`,
		`{"annotation":{"description":"提取"},"options":{"annotation_label_map":{" ":true}}}`,
		`{"annotation_format":"segment_annotation","annotation":{"start":1}}`,
		`{"annotation_format":"task_segment_list","annotation":[]}`,
		`{"annotation_format":"other","annotation":{}}`,
		`{"annotation_format":"video_annotation","annotation":[]}`,
		`{"annotation":"bad"}`,
		`{"annotation":{"start":"bad"}}`,
		`{"annotation":[1]}`,
		`{"audit_rule":"检查","options":{"review_mode":"slow"}}`,
		`{"audit_rule":"检查","options":{"check_items":["unknown"]}}`,
		`{"audit_rule":"` + strings.Repeat("甲", 5001) + `"}`,
	} {
		if _, err := prepare(sample(videoTemplate, invalidInput)); err == nil {
			t.Error("接受了不合规标注")
		}
	}
	p, err := prepare(sample(videoTemplate, `{"audit_rule":"取物","options":{"review_mode":"fast"}}`))
	if err != nil || p.FPS != 1 || p.Claim != nil {
		t.Fatal("纯规则核验错误")
	}
	for _, verdict := range []string{pass, review} {
		var result auditResult
		raw := []byte(`{"reviews":[{"index":1,"verdict":"` + verdict + `","issues":[],"evidence":"画面中的瓶子"}]}`)
		if !p.reviewAll(raw, nil, &result) || result.Video == nil || result.Verdict != verdict {
			t.Error("未保留整体判定", verdict)
		}
	}
}

// TestAuditEvidence 数据越界优先于模型结论，客观空隙不能仅靠模型描述生成。
func TestAuditEvidence(t *testing.T) {
	p, err := prepare(sample(timelineTemplate, `{"annotation":[{"start":0,"end":1,"action_text":"夹取"},{"start":2,"end":3,"caption":"放下"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	duration := 2.5
	const response = `{"reviews":[{"index":1,"verdict":"PASS","issues":[],"evidence":"夹住"},{"index":2,"verdict":"REJECT","evidence":"中间空白","issues":[{"issue_type":"contiguous_timeline","severity":"medium","suggestion":"补标空隙"}]}]}`
	var result auditResult
	if !p.reviewAll([]byte(response), &duration, &result) || result.Metrics.Rejected != 1 || len(result.Segments[1].Issues) != 2 {
		t.Fatal("未合并时间越界与实际空隙")
	}
	for _, finding := range result.Segments[1].Issues {
		if finding.Source != "local" {
			t.Error("模型结论覆盖了本地判定")
		}
	}
	for _, s := range []string{
		strings.Replace(response, "contiguous_timeline",
			"overlap_or_gap", 1),
		strings.Replace(response, "medium",
			"unknown", 1),
		strings.Replace(response, "补标空隙",
			"", 1),
	} {
		if p.reviewAll([]byte(s), nil, &auditResult{}) {
			t.Error("无效证据应拒绝")
		}
	}
	for _, input := range []string{
		`{"annotation":[{"start":-1,"end":1,"text":"动作"}]}`,
		`{"annotation":[{"start":0,"end":1}]}`,
		`{"annotation":[{"actions":[{"items":[{"items":[]}]}]}]}`,
		`{"annotation":[{"segment_id":"a","end":1,"text":"A"},{"segment_id":"a","end":2,"text":"B"}]}`,
	} {
		if _, err := prepare(sample(timelineTemplate, input)); err == nil {
			t.Error("接受无效时序")
		}
	}
	single, err := prepare(sample(segmentTemplate, `{"annotation":{"start":0,"end":2,"fine_label":"抓取"}}`))
	if err != nil || len(single.Segments) != 1 {
		t.Fatal("单片段解析失败")
	}
	if prompt, err := single.prompt(); err != nil || !strings.Contains(prompt, "抓取") {
		t.Error("缺少片段提示")
	}
}

// TestStatisticsLimits 缺失轨迹、重复标识和统计模板误带视频时必须在本地拒绝。
func TestStatisticsLimits(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"fps":10,"frames":[{"source_frame_index":0,"hands":[]},{"source_frame_index":1,"hands":[]}]}`,
		`{"fps":10,"sampling_stride":2,"frames":[{"source_frame_index":0,"hands":[]},{"source_frame_index":1,"hands":[]}]}`,
		`{"fps":10,"frames":[{"source_frame_index":0,"hands":[{"track_id":"x"},{"track_id":"x"}]},{"source_frame_index":1,"hands":[]}]}`,
	} {
		if new(plan).preparePose([]byte(raw)) == nil {
			t.Error("无效轨迹未拒绝")
		}
	}
	for _, raw := range []string{
		`{"other":1}`,
		`{"batch":{"results":[{}]}}`,
		`{"batch":{"results":[{"case_id":"x","audit_result":{"verdict":"INVALID"}}]}}`,
	} {
		if new(plan).prepareBatch([]byte(raw)) == nil {
			t.Error("无效批次未拒绝")
		}
	}
	for _, raw := range []json.RawMessage{
		sample(batchTemplate, "{}"),
		sample("invalid",
			`{"annotation":{}}`),
		sample(videoTemplate, `{"unknown":true}`),
		[]byte(`{"invalid":true}`),
	} {
		if _, err := prepare(raw); err == nil {
			t.Error("无效模板未拒绝")
		}
	}
	for _, s := range []string{"invalid", `{"summary":"https://example.test/clip"}`} {
		if _, ok := new(plan).report(embodiedcaption.InferenceResult{Summary: s}); ok {
			t.Error("无效解读被接受")
		}
	}
}

// TestAuditSubtask 确保质检可同时看到动作描述与训练指令，保留二者矛盾以供核查。
func TestAuditSubtask(t *testing.T) {
	raw := json.RawMessage(`[{"start":0.2,"subtask_start":0,"end":1,"description":"夹住蓝瓶","subtask":"夹起红瓶","skill":"Pick"}]`)
	projected, err := auditSegments(raw)
	if err != nil || strings.Contains(string(projected), "skill") {
		t.Fatal("质检分段投影错误")
	}
	p, err := prepare(sample(segmentTemplate, `{"annotation":`+string(projected)+`}`))
	if err != nil || len(p.Segments) != 1 || p.Segments[0].SubtaskStart == nil || *p.Segments[0].SubtaskStart != 0 || p.Segments[0].Subtask != "夹起红瓶" || p.Segments[0].Description != "夹住蓝瓶" {
		t.Fatal("质检丢失训练指令或原说明")
	}
}
