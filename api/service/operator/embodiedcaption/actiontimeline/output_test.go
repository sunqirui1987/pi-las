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
