// 本文件维护数据预检的工作节点输入和共享结果边界。
package precheck

import (
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// workflowSchema 分别声明公网输入和受限的公开样例，独立示例使用公网输入。
func workflowSchema() *operator.WorkflowSchema {
	base := operator.WorkflowTemplate{
		ID:      "run",
		Name:    "逐条预检",
		Project: projectResult,
		Inputs: []operator.Field{
			{
				Path:       "/inputs",
				Label:      "媒体与传感器",
				Type:       "array",
				Item:       "object",
				Min:        1,
				Required:   true,
				PerEpisode: true,
			},
			{Path: "/views", Label: "视角", Type: "array", Item: "object"},
			{Path: "/interval_seconds", Label: "检查区间（秒）", Type: "array", Item: "object"},
			{Path: "/preset_checks", Label: "检查项", Type: "array", Item: "object"},
			{
				Path:  "/media_resolution",
				Label: "媒体分辨率",
				Type:  "string",
				Enum:  []string{"low", "medium", "high", "xhigh"},
			},
		},
		Outputs: []operator.Field{
			{Label: "检查摘要", Type: "object", Semantic: "precheck.v1"},
			{Path: "/preset_checks", Label: "检查项", Type: "array", Item: "object", Required: true},
		},
	}
	return &operator.WorkflowSchema{
		Version: 2,
		ExampleTemplate: func(json.RawMessage) string {
			return "run"
		},
		Templates: []operator.WorkflowTemplate{base, las.SampleTemplate(base)},
	}
}

// projectResult 只提取检查名称、状态和计数。
func projectResult(template string, data json.RawMessage) (json.RawMessage, error) {
	invalid := errors.New("报告缺少已声明的结果字段")
	var report struct {
		Checks []struct {
			Type    string         `json:"type"`
			Summary map[string]int `json:"summary"`
			Items   []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"items"`
		} `json:"preset_checks"`
	}
	if json.Unmarshal(data, &report) != nil || len(report.Checks) == 0 {
		return nil, invalid
	}
	return json.Marshal(report)
}
