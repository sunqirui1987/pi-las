// 本文件验证隐私打码的公开样片、七牛输入、TOS 输出和仅检测回执。
package privacy

import (
	"encoding/json"
	"testing"
)

// TestPrivacyVideoContract 示例只提交处理前原片，允许带签名的七牛下载直链作为输入。
func TestPrivacyVideoContract(t *testing.T) {
	def := Definition()
	const base = "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_privacy_blur/"
	if def.VideoDemo == nil || def.VideoDemo.Before != base+"card.MOV" || def.VideoDemo.After != base+"card_blurred.mp4" {
		t.Fatal("原片与打码样片必须成对发布")
	}
	task := NewTask(nil)
	if err := task.ValidateInput(def.ExampleInput); err != nil {
		t.Fatal("示例输入不符合打码契约")
	}
	var sample struct {
		URL    string  `json:"url"`
		Render bool    `json:"render"`
		Ratio  float64 `json:"blur_sigma_ratio"`
	}
	if err := json.Unmarshal(def.ExampleInput, &sample); err != nil || sample.URL != def.VideoDemo.Before || !sample.Render || sample.Ratio != 0.04 {
		t.Fatal("演示输入必须以处理前地址生成打码视频")
	}
	const input = `{"url":"https://cdn.example.test/card.MOV?e=123&token=fixture","render":false,"output_tos_path":"tos://bucket/results"`
	for _, extra := range []string{`}`, `,"categories":["document","shipping_label","screen","card","code","license_plate"]}`} {
		if err := task.ValidateInput(json.RawMessage(input + extra)); err != nil {
			t.Fatal("仅检测模式应支持省略类别或明确指定六类")
		}
	}
	for _, raw := range []string{
		`{"url":"tos://bucket/card.MOV"}`,
		`{"url":["tos://bucket/card.MOV"],"output_tos_path":"tos://bucket/results"}`,
		`{"url":"tos://bucket/card.MOV","output_tos_path":"kodo://bucket/results"}`,
		`{"url":"tos://bucket/card.MOV","output_tos_path":"https://cdn.example.test/results"}`,
		`{"url":"tos://bucket/card.MOV","output_tos_path":"tos://bucket/results#part"}`,
		`{"url":"tos://bucket/card.MOV","output_tos_path":"tos://bucket/"}`,
	} {
		if err := task.ValidateInput(json.RawMessage(raw)); err == nil {
			t.Fatal("须拒绝多视频输入或未指定有效 TOS 目录的请求")
		}
	}
}

// TestPrivacyResultMedia 仅显式的空媒体地址可代表只生成检测文件。
func TestPrivacyResultMedia(t *testing.T) {
	const prefix = `{"media_type":"video","result_json":"tos://bucket/out/result.json"`
	for _, suffix := range []string{`}`, `,"output_tos_path":""}`, `,"output_tos_path":"kodo://bucket/result.mp4"}`, `,"output_tos_path":false}`} {
		if validResult(json.RawMessage(prefix + suffix)) {
			t.Fatal("不完整的媒体字段不应通过结果校验")
		}
	}
}

// TestExampleResult 验证发布示例可通过结果校验，缺少必要字段时拒绝结算。
func TestExampleResult(t *testing.T) {
	if !validResult(Definition().ExampleOutput) || validResult(json.RawMessage(`{}`)) {
		t.Fatal("示例输出或空对象处理错误")
	}
}

// TestDetectionOnly 允许仅检测回执的空媒体地址。
func TestDetectionOnly(t *testing.T) {
	if !validResult(json.RawMessage(`{"media_type":"video","output_tos_path":null,"result_json":"tos://bucket/task/result.json"}`)) {
		t.Fatal("仅输出 JSON 时允许空媒体地址")
	}
}
