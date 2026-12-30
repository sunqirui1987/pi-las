// 本文件离线检查示例、媒体地址、模板参数和敏感字段，不连接真实服务。
package las_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
)

// TestLASInputContracts 验证各算子在受理前即可判断的边界。
func TestLASInputContracts(t *testing.T) {
	depthTask := depth.NewTask(nil)
	precheckTask := precheck.NewTask(nil)
	const video = `{"inputs":[{"id":"one","type":"input_video","video_uri":"https://media.example.test/movie.mp4"}]`
	const imu = `{"inputs":[{"type":"input_imu","imu_uri":"https://media.example.test/imu.csv"}]`
	const mono = `{"camera_type":"monocular","video_url":"https://media.example.test/movie.mp4","template":{"id":"depth_intrinsics","paras":`
	const stereo = `{"camera_type":"stereo","video_url":["https://media.example.test/l","https://media.example.test/r"],"template":{"id":"stereo_standard","paras":{"input":{"camera_state":"rectified","calibration":{"width":640,"height":480,"baseline_mm":60,"left_K":[[500,0,320],[0,500,240],[0,0,1]],"right_K":[[500,0,320],[0,500,240],[0,0,1]]}},"output":{"depth":{"enabled":true}}}}}`
	cases := []struct {
		executor operator.TaskExecutor
		payload  string
		valid    bool
	}{
		{precheckTask, video + "}", true},
		{precheckTask, strings.Replace(video, "https:", "http:", 1) + "}", false},
		{precheckTask, strings.Replace(video, "https:", "tos:", 1) + "}", false},
		{depthTask, strings.Replace(mono, "https:", "tos:", 1) + `{}}}`, false},
		{depthTask, mono + `{}},"output_tos_path":"out"}`, false},
		{precheckTask, video + `,"preset_checks":[]}`, false},
		{precheckTask, video + `,"preset_checks":[{"type":"video_basic_v2","include":["unknown"]}]}`, false},
		{precheckTask, video + `,"views":[{"video":"missing"}]}`, false},
		{precheckTask, video + `,"interval_seconds":[{"start":3,"end":5},{"start":1,"end":4}]}`, false},
		{precheckTask, video + `,"interval_seconds":[{"start":3,"end":5},{"start":1,"end":3}]}`, true},
		{precheckTask, video + `,"custom_checks":[{"type":"test","options":[{"name":"covered","query":"镜头被遮挡？"}]}],"preset_checks":[]}`, false},
		{precheckTask, video + `,"ark_api_key":"forbidden"}`, false},
		{precheckTask, video + `,"custom_checks":[{"type":"test","options":[{"name":"test","query":"test","ark_\u0061pi_key":"forbidden"}]}]}`, false},
		{precheckTask, imu + "}", false},
		{precheckTask, imu + `,"preset_checks":[{"type":"imu_quality"}]}`, true},
		{precheckTask, `{"inputs":[{"type":"input_video","format":"mcap","video_uri":"https://media.example.test/v.mcap"}]}`, false},
		{precheckTask, `{"inputs":[{"type":"input_video","format":"mcap","video_uri":"https://media.example.test/v.mcap"}],"views":[{"topic":"/ego"}]}`, true},
		{depthTask, mono + `{"end_frame":36000,"frame_interval":2,"depth_mode":"metric"}}}`, true},
		{depthTask, mono + `{"end_frame":36001,"frame_interval":2}}}`, false},
		{depthTask, mono + `{"quality":"low"}}}`, false},
		{depthTask, strings.Replace(mono, "https://media.example.test", "http://example.com", 1) + `{}}}`, false},
		{depthTask, stereo, true},
		{depthTask, strings.Replace(stereo, "true", "false", 1), false},
		{depthTask, strings.Replace(stereo, "rectified", "raw", 1), false},
		{depthTask, strings.Replace(stereo, `,"https://media.example.test/r"`, "", 1), false},
	}
	for i, item := range cases {
		if !json.Valid([]byte(item.payload)) {
			t.Fatalf("用例 %d 不是合法 JSON", i)
		}
		if err := item.executor.ValidateInput(json.RawMessage(item.payload)); (err == nil) != item.valid {
			t.Errorf("用例 %d 校验结果不符：%v", i, err)
		}
	}
}

// TestVideoDemoContracts 核对公开原片与测试输入一致，参考结果不能混入任务请求。
func TestVideoDemoContracts(t *testing.T) {
	def := precheck.Definition()
	demo := def.VideoDemo
	if demo == nil || !strings.HasPrefix(demo.Before, "https://") || !strings.Contains(string(def.ExampleInput), demo.Before) {
		t.Fatal("预检的演示视频与输入示例不一致")
	}
	if !strings.Contains(string(depth.Definition().ExampleInput), "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_video_depth/mono/29c06e48-e178-421a-8c22-44b88884bd4e.mp4") {
		t.Fatal("深度估计应预填公开的单目样片")
	}
	var result struct {
		Presets []struct {
			Summary struct {
				Flagged int `json:"flagged_count"`
			} `json:"summary"`
			Items []struct {
				Status    string       `json:"status"`
				Intervals [][2]float64 `json:"interval_seconds"`
			} `json:"items"`
		} `json:"preset_checks"`
	}
	if err := json.Unmarshal(precheck.Definition().ExampleOutput, &result); err != nil || len(result.Presets) != 1 {
		t.Fatal("预检示例必须包含基础画质检查")
	}
	group := result.Presets[0]
	if group.Summary.Flagged != 1 || len(group.Items) != 1 || group.Items[0].Status != "flagged" {
		t.Fatal("预检示例统计应包含一次告警")
	}
	intervals := group.Items[0].Intervals
	if len(intervals) != 1 || intervals[0] != [2]float64{0, 10} {
		t.Fatal("黑屏应覆盖十秒样片的完整时间区间")
	}
}
