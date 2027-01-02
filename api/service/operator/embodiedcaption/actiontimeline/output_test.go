// 本文件验证独立调用和工作流共用的动作输出限制。
package actiontimeline

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestRequiredSubtask 验证每段指令、字节边界以及没有明确动作时的空数组。
func TestRequiredSubtask(t *testing.T) {
	const prefix = `{"task_description":"取物","segments":[{"start":0,"end":1,"skill":"Reach","description":"靠近","subtask":"移向瓶子"},{"start":1,"end":2,"skill":"Pick","description":"抓起瓶子"`
	for _, tail := range []string{"", `,"subtask":null`, `,"subtask":""`, `,"subtask":" \t　"`, `,"subtask":"\u0000"`, `,"subtask":"` + strings.Repeat("取", 342) + `"`} {
		if validateActions([]byte(prefix+tail+`}]}`), &input{}, nil) != "invalid_annotation_subtask" {
			t.Fatal("第二段缺少有效子任务时不得返回成功")
		}
	}
	for _, valid := range []string{outputExample, `{"task_description":"静止","segments":[]}`, prefix + `,"subtask":"` + strings.Repeat("取", 341) + `!"}]}`} {
		if validateActions([]byte(valid), &input{}, nil) != "" {
			t.Fatal("合法动作示例或空窗口被拒绝")
		}
	}
	var result struct {
		Summary string `json:"final_summary"`
	}
	if json.Unmarshal(Definition().ExampleOutput, &result) != nil || validateActions([]byte(result.Summary), &input{}, nil) != "" {
		t.Fatal("算子广场展示的回执违反逐段必填契约")
	}
}

// TestActionContract 仅接受可直接写入主轨的字段、类型、用量与有序时间段。
func TestActionContract(t *testing.T) {
	const segment = `{"start":0,"end":1,"skill":"旋转","description":"转动旋钮","subtask":"向右旋转"}`
	const prefix = `{"task_description":"调节音量","segments":[`
	for _, tc := range []struct{ body, reason string }{
		{strings.Replace(segment, "skill", "label", 1), "structure"},
		{strings.Replace(segment, `"end":1`, `"end":"1"`, 1), "structure"},
		{strings.Replace(segment, `"end":1`, `"end":1,"result":"成功"`, 1), "structure"},
		{strings.Replace(segment, `"end":1`, `"end":null`, 1), "time"},
		{strings.Replace(segment, "旋转", "", 1), "action"},
		{strings.Replace(segment, "旋转", strings.Repeat("s", 129), 1), "action"},
		{strings.Replace(segment, "转动旋钮", strings.Repeat("转", 342), 1), "action"},
		{segment + "," + segment, "overlap"},
		{strings.Replace(segment, `"start":0`, `"start":0,"subtask_start":0.1`, 1), "time"},
		{strings.Replace(segment, `"start":0`, `"start":0,"subtask_start":-1`, 1), "time"},
		{segment + "," + strings.Replace(segment, `"start":0,"end":1`, `"start":1.5,"end":2,"subtask_start":0.5`, 1), "time"},
		{strings.Repeat(segment+",", 128) + segment, "size"},
		{strings.Repeat(segment+",", 600) + segment, "size"},
	} {
		if reason := validateActions([]byte(prefix+tc.body+`]}`), &input{}, nil); reason != "invalid_annotation_"+tc.reason {
			t.Errorf("期望 %s，得到 %s", tc.reason, reason)
		}
	}
}
