// 本文件验证能否将模型输出作为可复用的时间线写回。
package embodiedcaption

import "testing"

// TestParseAnnotation 区分静止录制、未收到视频及非法动作切点。
func TestParseAnnotation(t *testing.T) {
	cases := []struct {
		name    string
		content string
		valid   bool
	}{
		{name: "静止画面", content: `{"task_description":"托盘静止，画面无操作","segments":[]}`, valid: true},
		{name: "未收到视频", content: `{"task_description":"未收到可分析的视频","segments":[]}`},
		{name: "连续切点与空档", content: `{"task_description":"搬运积木","segments":[{"start":0,"end":1,"skill":"grasp","object":"积木","description":"夹紧"},{"start":1,"end":2,"skill":"transport","description":"搬运"},{"start":4,"end":6,"skill":"release","description":"松开"}]}`, valid: true},
		{name: "重叠", content: `{"task_description":"搬运积木","segments":[{"start":0,"end":2,"skill":"grasp","description":"夹紧"},{"start":1,"end":3,"skill":"transport","description":"搬运"}]}`},
		{name: "越过片段尾部", content: `{"task_description":"搬运积木","segments":[{"start":0,"end":7,"skill":"grasp","description":"夹紧"}]}`},
		{name: "围栏包裹", content: "```json\n{\"task_description\":\"画面静止\",\"segments\":[]}\n```", valid: true},
		{name: "未知字段", content: `{"task_description":"画面静止","segments":[],"usage":3}`},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, err := parseAnnotation(item.content, 6)
			if (err == nil) != item.valid {
				t.Fatalf("标注接受状态与预期不同：%v", err)
			}
		})
	}
}
