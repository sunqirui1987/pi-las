// Package annotationquality 声明具身标注质检的公开契约与执行依赖。
package annotationquality

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	// ID 标识工作台模型质检，独立于任何上游服务编号。
	ID               = "embodied_annotation_quality_check"
	seedModel        = "bytedance/doubao-seed-2-1-pro"
	videoTemplate    = "video_annotation"
	segmentTemplate  = "segment_description"
	timelineTemplate = "action_timeline"
	batchTemplate    = "batch_report"
	poseTemplate     = "hand_pose"
)

// Definition 提供具身标注质检的接入说明、测试输入和回执示例。
func Definition() operator.TaskDefinition {
	examples := testExamples()
	return operator.TaskDefinition{
		TaskSummary: operator.TaskSummary{
			ID:          ID,
			Name:        "具身标注质检",
			Category:    "视频理解",
			Icon:        "quality",
			Description: "本地算法检查时间线与标注结构，Seed 2.1 Pro 对照视频复核动作、对象和切分，逐段给出证据与修改建议。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: "使用平台大模型连接的 " + seedModel + "。视频资产填写可读的公网 HTTPS 直链。标注使用原视频秒数，保留片段原顺序。",
			Parameters: []operator.Parameter{
				{
					Name:        "template_name",
					Type:        "string",
					Required:    true,
					Description: "video_annotation、segment_description、action_timeline、hand_pose 或 batch_report。",
				},
				{
					Name:        "assets",
					Type:        "object[]",
					Description: "视频模板必须且仅提供被引用的一项 kind=video 资产，包含 asset_id 和 uri。",
				},
				{
					Name:        "inputs",
					Type:        "object",
					Required:    true,
					Description: "视频模板填写 annotation、annotation_format、audit_rule 和 options。非视频模板提供内联帧或批次结果。",
				},
			},
		},
		TaskOutput: operator.TaskOutput{
			OutputHint: "COMPLETED 表示执行完成。视频模板的 result.verdict 为 PASS、REJECT 或 REVIEW，证据不足时需人工复核。批次与手部轨迹模板返回本地统计和解读。",
			ResultView: operator.QualityReport,
		},
		ExamplePair:  examples[0].ExamplePair,
		TestExamples: examples,
		SetupHint:    "管理员需在平台管理中配置支持 Seed 2.1 Pro 的大模型连接。",
		Limits: []operator.UsageLimit{
			{
				Label:       "视频质检",
				Description: "video_annotation 核验整体目标，segment_description 核验片段描述，action_timeline 检查切分。一次一段视频，最多三层、600 个叶子片段。",
			},
			{
				Label:       "业务规则",
				Description: "核验结果标签时须填写 audit_rule。中文标签可通过 options.annotation_label_map 映射为布尔值。",
			},
			{
				Label:       "本地统计",
				Description: "batch_report 使用 inputs.batch.results，hand_pose 使用 inputs.frames 和 fps。仅提交内联数据，整份输入不超过 512 KiB。",
			},
		},
		VideoDemo: &operator.VideoDemo{
			Title:       "电路板操作样片",
			Description: "此处仅展示公开样片，实际质检使用输入中的视频地址。",
			Before:      "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_annotation_quality_check/v1/input.mp4",
		},
		ExternalData:   "将视频链接、标注和审核规则发送至平台大模型连接的 Seed 2.1 Pro。批次和手部姿态仅发送本地检查摘要。请确认数据授权和推理费用。",
		ExternalAction: "发送给 Seed 并质检",
		TaskExecution: operator.TaskExecution{
			Dependency: operator.Dependency{
				Connection:     operator.ModelConnection,
				ConfigRevision: "annotation-quality-seed-v1-" + seedModel,
			},
		},
	}
}
