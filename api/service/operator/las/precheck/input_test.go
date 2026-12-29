// 本文件验证预检输入组合、视角范围和自定义规则选择。
package precheck

import (
	"strings"
	"testing"
)

// TestMultiViewInputs 普通视频不可冒充 MCAP 时序源；纯 IMU 不接受视频检查。
func TestMultiViewInputs(t *testing.T) {
	const video = `{"type":"input_video","video_uri":"tos://media/demo.mp4"}`
	const imu = `{"type":"input_imu","imu_uri":"tos://media/log.csv"}`
	const custom = `{"type":"review","options":[{"name":"grasp","query":"检测夹取"}]}`
	const view = `{"id":"cam","video":"input_video","topic":"front"}`
	const mcap = `{"type":"input_video","format":"mcap","video_uri":"tos://media/sample.mcap"}`
	const timing = `"preset_checks":[{"type":"multi_view_timing"}]`
	for _, tc := range []struct {
		input, options string
		valid, ark     bool
	}{
		{imu, `"preset_checks":[{"type":"imu_quality"}]`, true, false},
		{imu, timing, false, false},
		{mcap, `"views":[` + view + `],` + timing, true, false},
		{mcap, `"views":[` + view + `], "preset_checks":[{"type":"multi_view_timing","view_ids":["cam"]}]`, true, false},
		{mcap, `"views":[` + view + "," + view + `]`, false, false},
		{video, timing, false, false},
		{video, `"views":[{"crop":{"x":0,"y":0,"width":1,"height":0.5}}]`, true, false},
		{video, `"interval_seconds":[{"start":0,"end":1},{"start":0.5,"end":2}]`, false, false},
		{video, `"media_resolution":"tiny"`, false, false},
		{video + "," + video, "", false, false},
		{video + "," + imu, `"preset_checks":[{"type":"imu_quality"},{"type":"video_basic_v2","options":[{"name":"blackScreen"}]}]`, true, false},
		{video + `,{"type":"input_text","text":"桌面"}`, `"custom_checks":[` + custom + `]`, true, true},
		{video + `,{"type":"input_text","text":"桌面"}`, "", false, false},
		{`{"type":"input_video","id":" ","video_uri":"x"}`, "", false, false},
		{`{"type":"input_video","format":"csv"}`, "", false, false},
		{`{"type":"input_imu","format":"other"}`, "", false, false},
		{`{"type":"other"}`, "", false, false},
	} {
		raw := `{"inputs":[` + tc.input + `]`
		if tc.options != "" {
			raw += "," + tc.options
		}
		media, err := parseInput([]byte(raw + "}"))
		if (err == nil) != tc.valid || media.NeedsArk != tc.ark {
			t.Errorf("输入组合判定错误 %s %s: %v", tc.input, tc.options, err)
		}
	}
	for _, rule := range []string{
		`{"type":"unknown"}`,
		`{"type":"fisheye","view_ids":["other"]}`,
		`{"type":"fisheye","options":[{"name":"blackScreen"}]}`,
		`{"type":"fisheye","options":[{"name":"fisheyeView","fps":0}]}`,
		`{"type":"fisheye"},{"type":"fisheye"}`,
	} {
		if _, err := parseInput([]byte(`{"inputs":[` + video + `],"preset_checks":[` + rule + `]}`)); err == nil {
			t.Error("无效预设", rule)
		}
	}
	for _, rule := range []string{
		strings.Replace(custom, "grasp",
			"_review", 1),
		strings.Replace(custom, "检测夹取",
			" ", 1),
	} {
		if _, err := parseInput([]byte(`{"inputs":[` + video + `],"custom_checks":[` + rule + `]}`)); err == nil {
			t.Error("接受无效规则")
		}
	}
}
