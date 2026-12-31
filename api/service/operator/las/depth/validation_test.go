// 本文件验证单目采样、拼接双目与校准矩阵约束。
package depth

import (
	"strings"
	"testing"
)

// TestDepthFrames 覆盖采样上界、非法分辨率、错误媒体和产物清单。
func TestDepthFrames(t *testing.T) {
	const prefix = `{"camera_type":"monocular","video_url":"https://media.example.test/a.mp4","template":{"id":"depth","paras":`
	for _, params := range []string{
		`{"quality":"invalid"}`,
		`{"start_frame":-1}`,
		`{"end_frame":0}`,
		`{"frame_interval":0}`,
		`{"depth_mode":"other"}`,
		`{"unknown":true}`,
		`{"end_frame":36001,"frame_interval":2}`,
	} {
		if _, err := parseInput([]byte(prefix + params + "}}")); err == nil {
			t.Error(params)
		}
	}
	for _, raw := range []string{
		`{"unknown":1}`,
		`{"template":{"id":"depth"}}`,
		`{"template":{"id":"invalid"}}`,
		`{"output_tos_path":"https://invalid.test"}`,
	} {
		if _, err := parseInput([]byte(raw)); err == nil {
			t.Error(raw)
		}
	}
	for _, raw := range []string{
		`{"clazz":"other"}`,
		`{"artifacts":[{}]}`,
		`{"artifacts":[{"name":"file","url":"bad"}]}`,
	} {
		if validResult([]byte(raw)) {
			t.Error(raw)
		}
	}
}

// TestPackedCalibration 两个裁剪区可相邻但不能重叠，每个区域须与标定尺寸相同。
func TestPackedCalibration(t *testing.T) {
	const params = `{"input":{"camera_state":"rectified","calibration":{"width":640,"height":480,"baseline_mm":60,"left_K":[[1,0,0],[0,1,0],[0,0,1]],"right_K":[[1,0,0],[0,1,0],[0,0,1]]},"video_layout":{"mode":"packed","left_roi":{"x0":0,"y0":0,"x1":640,"y1":480},"right_roi":{"x0":640,"y0":0,"x1":1280,"y1":480}}},"output":{"depth":{"enabled":true}}}`
	if packed, err := stereoOptions([]byte(params)); err != nil || !packed {
		t.Fatalf("拒绝合法拼接: %v", err)
	}
	for _, change := range [][2]string{
		{"rectified", "raw"},
		{"rectified", "unknown"},
		{"true", "false"},
		{"1280", "1279"},
		{"60", "0"},
		{"camera_state", "bad"},
	} {
		if _, err := stereoOptions([]byte(strings.Replace(params, change[0], change[1], 1))); err == nil {
			t.Error(change)
		}
	}
	overlap := strings.NewReplacer(`"x0":640`, `"x0":639`, `"x1":1280`, `"x1":1279`).Replace(params)
	if _, err := stereoOptions([]byte(overlap)); err == nil {
		t.Error("接受重叠区域")
	}
}

// TestDepthArtifactNames 允许供应商按分块组织文件，结果中不保留目录、下载地址和签名。
func TestDepthArtifactNames(t *testing.T) {
	value, err := projectResult("so101_front", []byte(`{"artifacts":[{"name":"chunk-0/depth.npz","url":"https://example.test/?token=private"}]}`))
	if err != nil || string(value) != `{"artifacts":["depth.npz"]}` {
		t.Fatal("未提取分块产物文件名")
	}
	for _, name := range []string{"", ".", "../file", "/file", "https://example.test/file", "folder/name?token=private", "folder/%2e%2e/file"} {
		if _, err := projectResult("so101_front", []byte(`{"artifacts":[{"name":"`+name+`"}]}`)); err == nil {
			t.Fatal("应拒绝无效名称或链接")
		}
	}
}
