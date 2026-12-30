// 本文件离线验证输入解析、本地算法和模型结果合并，不向云端发送样本。
package annotationquality

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// sample 构造固定的公网地址，纯规则测试不解析域名。
func sample(template, inputs string) json.RawMessage {
	return json.RawMessage(`{"model_name":"quality-fixture","template_name":"` + template + `","assets":[{"asset_id":"video","kind":"video","uri":"https://example.test/video.mp4"}],"inputs":` + inputs + `}`)
}

// TestExamples 验证五种模板能独立提交，统计仅传入必要字段。
func TestExamples(t *testing.T) {
	def, err := Definition().WithExampleModel("quality-fixture")
	if err != nil {
		t.Fatal(err)
	}
	if def.Dependency.Connection != operator.ModelConnection || len(def.TestExamples) != 5 || !strings.Contains(string(def.ExampleInput), def.VideoDemo.Before) {
		t.Fatal("质检必须使用模型连接和完整演示")
	}
	for _, example := range def.TestExamples {
		p, err := prepare(example.ExampleInput)
		if err != nil {
			t.Fatalf("%s 示例失败 %v", example.Name, err)
		}
		var result output
		if err := json.Unmarshal(example.ExampleOutput, &result); err != nil || result.Template != p.Template || result.Status != "completed" {
			t.Fatalf("%s 输入与输出模板不匹配", example.Name)
		}
		if p.ModelName != "quality-fixture" {
			t.Fatal("质检模板未采用请求中的模型")
		}
		if example.ShowVideo != (p.URL != "") || !reflect.DeepEqual(result.Result.Batch, p.Batch) || !reflect.DeepEqual(result.Result.Pose, p.Pose) {
			t.Fatalf("%s 样片或本地统计与输入不符", example.Name)
		}
		if len(result.Result.Segments) != len(p.Segments) || (p.Template == videoTemplate) != (result.Result.Video != nil) {
			t.Fatalf("%s 示例未覆盖所有审核单元", example.Name)
		}
		for index, segment := range p.Segments {
			row := result.Result.Segments[index]
			if row.Segment == nil || *row.Segment != segment {
				t.Fatalf("%s 示例片段顺序或时间不符", example.Name)
			}
		}
		switch p.Template {
		case videoTemplate:
			if p.Claim == nil || !*p.Claim || p.Rule == "" {
				t.Fatal("中文任务结果未转换为待核对的主张")
			}
		case segmentTemplate:
			if len(p.Segments) != 1 {
				t.Fatal("单片段示例丢失")
			}
		case timelineTemplate:
			if len(p.Segments) != 5 || p.Segments[2].ID != "board-03" {
				t.Fatal("五段演示顺序变化")
			}
		case batchTemplate:
			prompt, err := p.prompt()
			if err != nil || strings.Contains(prompt, "case-01") || p.Batch.Rate != 0.5 {
				t.Fatal("批次应只传汇总")
			}
		case poseTemplate:
			if len(p.Pose.Gaps) != 1 || p.Pose.Gaps[0].Frames != 2 || p.Pose.Gaps[0].Start != 1.0/30 || p.Pose.Gaps[0].End != 0.1 {
				t.Fatal("缺帧区间不准确")
			}
		}
	}
}

// TestInputBoundaries 验证格式识别、业务标签、嵌套片段、地址与密钥边界。
func TestInputBoundaries(t *testing.T) {
	valid := sample(segmentTemplate, `{"annotation":{"task":{"description":"收纳"},"segments":[{"sub_segments_info":[{"end":1,"action_text":"拿起"},{"end":2,"caption":"放下"}]}]}}`)
	p, err := prepare(valid)
	if err != nil || p.Goal != "收纳" || len(p.Segments) != 2 || p.Segments[1].Start != 1 || p.Segments[0].Description != "拿起" {
		t.Fatal("层级片段或省略时间解析错误")
	}
	for _, raw := range []json.RawMessage{
		json.RawMessage(strings.Replace(string(valid), `"model_name":"quality-fixture",`, "", 1)),
		json.RawMessage(strings.Replace(string(valid), "quality-fixture", "   ", 1)),
		json.RawMessage(strings.Replace(string(valid), "quality-fixture", operator.ExampleModelPlaceholder, 1)),
		json.RawMessage(strings.Replace(string(valid), "quality-fixture", strings.Repeat("模", 129), 1)),
		sample(videoTemplate, `{"annotation":{"result":"完成"}}`),
		sample(videoTemplate, `{"annotation":{"result":"自定义"},"audit_rule":"核验"}`),
		sample(videoTemplate, `{"annotation":{"result":"完成"},"audit_rule":"核验","options":{"annotation_label_map":{"完成":"true"}}}`),
		sample(segmentTemplate, `{"annotation_format":"segment_annotation","annotation":{"end":1,"description":"拿起"}}`),
		sample(segmentTemplate, `{"annotation":[{"start":2,"end":1,"description":"拿起"}]}`),
		sample(timelineTemplate, `{"annotation":[{"end":1,"segment_id":"a","text":"拿起"},{"end":2,"segment_id":"a","text":"放下"}]}`),
		sample(timelineTemplate, `{"annotation":[{"end":1,"description":"拿起","ark_api_key":"forbidden"}]}`),
		sample(timelineTemplate, `{"annotation":[{"end":1,"description":"拿起"}],"options":{"check_items":["bogus"]}}`),
		json.RawMessage(strings.Replace(string(valid), "https://example.test", "tos://bucket", 1)),
		json.RawMessage(strings.Replace(string(valid), "example.test", "127.0.0.1", 1)),
		json.RawMessage(`{"model_name":"quality-fixture","template_name":"batch_report","inputs":{"batch":{"results":[]}}}`),
		json.RawMessage(`{"model_name":"quality-fixture","template_name":"hand_pose","inputs":{"fps":30,"frames":[{"source_frame_index":1,"hands":[]},{"source_frame_index":0,"hands":[]}]}}`),
	} {
		if _, err := prepare(raw); err == nil {
			t.Errorf("错误输入被接受 %s", raw)
		}
	}
}

// TestAuditMerge 验证本地时间检查不被模型通过覆盖，证据不足不会错误放行。
func TestAuditMerge(t *testing.T) {
	p, err := prepare(sample(timelineTemplate, `{"annotation":[{"end":2,"text":"拾取"},{"start":1,"end":3,"text":"移动"},{"start":4,"end":6,"text":"放置"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	reply := embodiedcaption.InferenceResult{Summary: `{"reviews":[{"index":3,"verdict":"PASS","issues":[],"evidence":"放置"},{"index":1,"verdict":"REVIEW","issues":[],"evidence":"视野受阻"},{"index":2,"verdict":"PASS","issues":[],"evidence":"移动"}]}`}
	raw, ok := p.report(reply)
	var report output
	if !ok || json.Unmarshal(raw, &report) != nil {
		t.Fatal("合法模型报告未通过")
	}
	result := report.Result
	if result.Verdict != reject || result.Metrics.Rejected != 2 || result.Metrics.Review != 1 || result.Evidence != "insufficient" || !result.Segments[1].has("overlap_or_gap") || !result.Segments[2].has("contiguous_timeline") {
		t.Fatal("时序缺陷、复核状态或原序未保留")
	}
	for _, bad := range []string{
		`{"reviews":[]}`,
		strings.Replace(reply.Summary, `"index":3`, `"index":2`, 1),
		strings.Replace(reply.Summary, "PASS", "REJECT", 1),
		strings.Replace(reply.Summary, "放置", "", 1),
		strings.Replace(reply.Summary, "放置", "https://example.test", 1),
	} {
		if _, ok := p.report(embodiedcaption.InferenceResult{Summary: bad}); ok {
			t.Fatal("不完整或无效的模型回复不应通过输出校验")
		}
	}
}
