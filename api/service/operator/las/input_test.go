// 本文件离线检查示例、媒体地址、模板参数和敏感字段，不连接真实服务。
package las_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/privacy"
)

// TestLASInputContracts 验证各算子在受理前即可判断的边界。
func TestLASInputContracts(t *testing.T) {
	privacyTask := privacy.NewTask(nil)
	depthTask := depth.NewTask(nil)
	precheckTask := precheck.NewTask(nil)
	const blur = `{"url":"http://video.example.test/movie.mp4","output_tos_path":"tos://bucket/out"`
	const video = `{"inputs":[{"id":"one","type":"input_video","video_uri":"tos://bucket/movie.mp4"}]`
	const imu = `{"inputs":[{"type":"input_imu","imu_uri":"tos://bucket/imu.csv"}]`
	const mono = `{"camera_type":"monocular","video_url":"tos://bucket/movie.mp4","template":{"id":"depth_intrinsics","paras":`
	const stereo = `{"camera_type":"stereo","video_url":["tos://bucket/l","tos://bucket/r"],"template":{"id":"stereo_standard","paras":{"input":{"camera_state":"rectified","calibration":{"width":640,"height":480,"baseline_mm":60,"left_K":[[500,0,320],[0,500,240],[0,0,1]],"right_K":[[500,0,320],[0,500,240],[0,0,1]]}},"output":{"depth":{"enabled":true}}}}}`
	cases := []struct {
		executor operator.TaskExecutor
		payload  string
		valid    bool
	}{
		{privacyTask, blur + `,"render":false,"blur_sigma_ratio":0.25}`, true},
		{privacyTask, blur + `,"categories":[]}`, false},
		{privacyTask, blur + `,"categories":["screen","screen"]}`, false},
		{privacyTask, blur + `,"categories":["face"]}`, false},
		{privacyTask, blur + `,"blur_sigma_ratio":0}`, false},
		{privacyTask, blur + `,"blur_sigma_ratio":0.251}`, false},
		{privacyTask, blur + `,"render":null}`, false},
		{privacyTask, blur + `,"url":"tos://bucket/second"}`, false},
		{privacyTask, strings.Replace(blur, "out\"", "out?secret=x\"", 1) + "}", false},
		{privacyTask, strings.Replace(blur, "video.example.test", "127.0.0.1", 1) + "}", false},
		{precheckTask, video + "}", true},
		{precheckTask, video + `,"preset_checks":[]}`, false},
		{precheckTask, video + `,"preset_checks":[{"type":"video_basic_v2","include":["unknown"]}]}`, false},
		{precheckTask, video + `,"views":[{"video":"missing"}]}`, false},
		{precheckTask, video + `,"interval_seconds":[{"start":3,"end":5},{"start":1,"end":4}]}`, false},
		{precheckTask, video + `,"interval_seconds":[{"start":3,"end":5},{"start":1,"end":3}]}`, true},
		{precheckTask, video + `,"custom_checks":[{"type":"test","options":[{"name":"covered","query":"镜头被遮挡？"}]}],"preset_checks":[]}`, true},
		{precheckTask, video + `,"ark_api_key":"forbidden"}`, false},
		{precheckTask, video + `,"custom_checks":[{"type":"test","options":[{"name":"test","query":"test","ark_\u0061pi_key":"forbidden"}]}]}`, false},
		{precheckTask, imu + "}", false},
		{precheckTask, imu + `,"preset_checks":[{"type":"imu_quality"}]}`, true},
		{precheckTask, `{"inputs":[{"type":"input_video","format":"mcap","video_uri":"tos://bucket/v.mcap"}]}`, false},
		{precheckTask, `{"inputs":[{"type":"input_video","format":"mcap","video_uri":"tos://bucket/v.mcap"}],"views":[{"topic":"/ego"}]}`, true},
		{depthTask, mono + `{"end_frame":36000,"frame_interval":2,"depth_mode":"metric"}}}`, true},
		{depthTask, mono + `{"end_frame":36001,"frame_interval":2}}}`, false},
		{depthTask, mono + `{"quality":"low"}}}`, false},
		{depthTask, strings.Replace(mono, "tos://bucket", "http://example.com", 1) + `{}}}`, false},
		{depthTask, stereo, true},
		{depthTask, strings.Replace(stereo, "true", "false", 1), false},
		{depthTask, strings.Replace(stereo, "rectified", "raw", 1), false},
		{depthTask, strings.Replace(stereo, `,"tos://bucket/r"`, "", 1), false},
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
	for _, def := range []operator.TaskDefinition{privacy.Definition(), precheck.Definition()} {
		demo := def.VideoDemo
		if demo == nil || !strings.HasPrefix(demo.Before, "https://") || !strings.Contains(string(def.ExampleInput), demo.Before) {
			t.Fatalf("%s 的演示视频与输入示例不一致", def.ID)
		}
		if def.ID == privacy.ID && (!strings.HasSuffix(demo.After, "/card_blurred.mp4") || strings.Contains(string(def.ExampleInput), demo.After)) {
			t.Fatal("打码后的视频仅用于对照")
		}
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
