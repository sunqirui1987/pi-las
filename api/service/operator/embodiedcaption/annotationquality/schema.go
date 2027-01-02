// 本文件声明五种质检模板的内部字段，媒体引用不进入普通业务正文。
package annotationquality

import (
	"encoding/json"
	"errors"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// workflowSchema 仅为视频模板提供受控机位，批次和手姿绑定本条内联数据。
func workflowSchema() *operator.WorkflowSchema {
	schema := &operator.WorkflowSchema{Version: 2, ExampleTemplate: exampleTemplate}
	for _, item := range []struct{ id, name string }{
		{timelineTemplate, "动作时间线"},
		{videoTemplate, "视频级标注"},
		{segmentTemplate, "片段描述"},
		{batchTemplate, "批次报告"},
		{poseTemplate, "手部姿态"},
	} {
		inputs := []operator.Field{
			{
				Path:    "/template_name",
				Type:    "string",
				Source:  "constant",
				Default: []byte(strconv.Quote(item.id)),
			},
		}
		outputs := []operator.Field{{Label: "质检结果", Type: "object", Semantic: item.id + ".v1"}}
		switch item.id {
		case batchTemplate:
			inputs = append(inputs, embodiedcaption.ModelField(),
				operator.Field{
					Path:       "/inputs/batch/results",
					Label:      "本条检查结果",
					Type:       "array",
					Item:       "object",
					Required:   true,
					PerEpisode: true,
					Min:        1,
				})
			outputs = append(outputs, operator.Field{
				Path:     "/batch_report",
				Type:     "object",
				Label:    "统计",
				Required: true,
			})
		case poseTemplate:
			inputs = append(inputs, embodiedcaption.ModelField(),
				operator.Field{
					Path:       "/inputs/frames",
					Label:      "手姿帧",
					Type:       "array",
					Item:       "object",
					Required:   true,
					PerEpisode: true,
					Min:        1,
				},
				operator.Field{
					Path:     "/inputs/fps",
					Label:    "帧率",
					Type:     "number",
					Required: true,
					Source:   "episode",
					Select:   "/fps",
				},
				operator.Field{
					Path:  "/inputs/minimum_missing_frames",
					Label: "连续缺失帧数",
					Type:  "integer",
				})
			outputs = append(outputs, operator.Field{
				Path:     "/hand_pose_summary",
				Label:    "统计",
				Type:     "object",
				Required: true,
			})
		default:
			inputs = append(inputs, embodiedcaption.VideoFields()...)
			inputs = append(inputs,
				operator.Field{Path: "/inputs/audit_rule", Label: "审核规则", Type: "string", Max: 5000},
				operator.Field{
					Path:    "/inputs/options/review_mode",
					Label:   "审查模式",
					Type:    "string",
					Enum:    []string{"fast", "balanced", "strict"},
					Default: []byte(`"balanced"`),
				})
			outputs = append(outputs, operator.Field{
				Path:     "/verdict",
				Label:    "结论",
				Type:     "string",
				Required: true,
			})
			if item.id == videoTemplate {
				inputs = append(inputs, operator.Field{
					Path:  "/inputs/annotation",
					Label: "视频标注",
					Type:  "object",
				})
			} else {
				inputs = append(inputs,
					operator.Field{
						Path:    "/inputs/annotation_format",
						Type:    "string",
						Source:  "constant",
						Default: []byte(`"segment_list"`),
					},
					operator.Field{
						Path:       "/inputs/annotation",
						Label:      "标注分段",
						Type:       "array",
						Item:       "object",
						Semantic:   "audit_segments.v1",
						Accepts:    "action_segments.v1",
						Convert:    auditSegments,
						Required:   true,
						Min:        1,
						Max:        600,
						PerEpisode: true,
					})
				outputs = append(outputs, operator.Field{
					Path:     "/metrics",
					Label:    "指标",
					Type:     "object",
					Required: true,
				})
			}
		}
		schema.Templates = append(schema.Templates, operator.WorkflowTemplate{
			ID:      item.id,
			Name:    item.name,
			Inputs:  inputs,
			Outputs: outputs,
			Project: projectResult,
		})
	}
	return schema
}

// projectResult 按模板提取结论和统计，省略逐段证据。
func projectResult(template string, data json.RawMessage) (json.RawMessage, error) {
	invalid := errors.New("报告缺少已声明的结果字段")
	var report struct {
		Template string `json:"template_name"`
		Result   struct {
			Verdict string          `json:"verdict,omitempty"`
			Metrics json.RawMessage `json:"metrics,omitempty"`
			Batch   json.RawMessage `json:"batch_report,omitempty"`
			Pose    json.RawMessage `json:"hand_pose_summary,omitempty"`
		} `json:"result"`
	}
	if json.Unmarshal(data, &report) != nil || report.Template != template {
		return nil, invalid
	}
	return json.Marshal(report.Result)
}

// auditSegments 只选取质检需要的时间、描述和子任务指令，保留动作原结果中的技能标签。
func auditSegments(raw json.RawMessage) (json.RawMessage, error) {
	var segments []struct {
		Start        *float64 `json:"start"`
		End          *float64 `json:"end"`
		Description  string   `json:"description"`
		SubtaskStart *float64 `json:"subtask_start,omitempty"`
		Subtask      string   `json:"subtask,omitempty"`
	}
	if err := json.Unmarshal(raw, &segments); err != nil {
		return nil, err
	}
	return json.Marshal(segments)
}

// exampleTemplate 从本算子的独立输入中提取示例所属模板，非法值由发布检查拒绝。
func exampleTemplate(raw json.RawMessage) string {
	var input struct {
		Template string `json:"template_name"`
	}
	if json.Unmarshal(raw, &input) != nil {
		return ""
	}
	return input.Template
}
