// 本文件验证预检输入组合、视角范围和内置规则限制。
package precheck

import "testing"

// TestMultiViewInputs 普通视频不可冒充 MCAP 时序源；纯 IMU 不接受视频检查。
func TestMultiViewInputs(t *testing.T) {
	const video = `{"type":"input_video","video_uri":"https://media.example.test/demo.mp4"}`
	const imu = `{"type":"input_imu","imu_uri":"https://media.example.test/log.csv"}`
	const custom = `{"type":"review","options":[{"name":"grasp","query":"检测夹取"}]}`
	const view = `{"id":"cam","video":"input_video","topic":"front"}`
	const mcap = `{"type":"input_video","format":"mcap","video_uri":"https://media.example.test/sample.mcap"}`
	const timing = `"preset_checks":[{"type":"multi_view_timing"}]`
	for _, tc := range []struct {
		input, options string
		valid          bool
	}{
		{imu, `"preset_checks":[{"type":"imu_quality"}]`, true},
		{imu, timing, false},
		{mcap, `"views":[` + view + `],` + timing, true},
		{mcap, `"views":[` + view + `], "preset_checks":[{"type":"multi_view_timing","view_ids":["cam"]}]`, true},
		{mcap, `"views":[` + view + "," + view + `]`, false},
		{video, timing, false},
		{video, `"views":[{"crop":{"x":0,"y":0,"width":1,"height":0.5}}]`, true},
		{video, `"interval_seconds":[{"start":0,"end":1},{"start":0.5,"end":2}]`, false},
		{video, `"media_resolution":"tiny"`, false},
		{video + "," + video, "", false},
		{video + "," + imu, `"preset_checks":[{"type":"imu_quality"},{"type":"video_basic_v2","options":[{"name":"blackScreen"}]}]`, true},
		{video, `"custom_checks":[` + custom + `]`, false},
		{video + `,{"type":"input_text","text":"桌面"}`, "", false},
		{`{"type":"input_video","id":" ","video_uri":"x"}`, "", false},
		{`{"type":"input_video","format":"csv"}`, "", false},
		{`{"type":"input_imu","format":"other"}`, "", false},
		{`{"type":"other"}`, "", false},
	} {
		raw := `{"inputs":[` + tc.input + `]`
		if tc.options != "" {
			raw += "," + tc.options
		}
		_, err := parseInput([]byte(raw + "}"))
		if (err == nil) != tc.valid {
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
}
