// Package operator 注册代码算子，提供目录及一次业务执行的契约。
package operator

import (
	"bytes"
	"encoding/json"
)

// TaskDefinition 是目录、API 文档和在线测试共用的声明。嵌入字段保持详情 JSON 扁平。
type TaskDefinition struct {
	TaskSummary
	TaskInput
	TaskOutput
	ExamplePair
	TestExamples []TestExample `json:"test_examples,omitempty"`

	// SetupHint 说明接入前需要配置的服务。
	SetupHint string       `json:"setup_hint,omitempty"`
	Limits    []UsageLimit `json:"limits,omitempty"`
	VideoDemo *VideoDemo   `json:"video_demo,omitempty"`

	// ExternalData 非空时必须逐次确认外发，ExternalAction 为确认按钮文案。
	ExternalData   string `json:"external_data,omitempty"`
	ExternalAction string `json:"external_action,omitempty"`

	TaskExecution `json:"-"`
}

// TaskSummary 是广场卡片所需的公开信息。
type TaskSummary struct {
	ID          string `json:"operator_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Icon        string `json:"icon,omitempty"`
}

// TaskInput 声明业务 data 的类型和字段。
type TaskInput struct {
	InputType  string      `json:"input_type"`
	InputHint  string      `json:"input_hint,omitempty"`
	Parameters []Parameter `json:"parameters,omitempty"`
}

// Parameter 按文档顺序说明对象字段，Format 选择在线测试的格式检查。
type Parameter struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required,omitempty"`
	Format      string `json:"format,omitempty"`
	Description string `json:"description"`
}

// TOSDirectory 指定需要替换示例桶的 TOS 目录参数。
const TOSDirectory = "tos_directory"

// TaskOutput 指定成功回执的展示方式，默认显示完整 JSON。
type TaskOutput struct {
	OutputHint string `json:"output_hint,omitempty"`
	// JSONResultField 指向可展开的 JSON 字符串，也供工作节点提取结构化结果。
	JSONResultField string     `json:"json_result_field,omitempty"`
	ResultView      ResultView `json:"result_view,omitempty"`
}

// ResultView 只允许选择控制台内置报告，不包含可执行代码。
type ResultView string

const (
	PrivacyReport  ResultView = "privacy"
	PrecheckReport ResultView = "precheck"
	QualityReport  ResultView = "annotation_quality"
)

// ExamplePair 将同一次调用的输入与成功输出放在一起，保留原始 JSON 类型。
type ExamplePair struct {
	ExampleInput  json.RawMessage `json:"example_input"`
	ExampleOutput json.RawMessage `json:"example_output"`
}

// TestExample 声明一个可选模板的完整示例，首项与详情默认示例一致。
type TestExample struct {
	Name      string `json:"name"`
	ShowVideo bool   `json:"show_video,omitempty"`
	ExamplePair
}

// UsageLimit 说明单项媒体或存储限制，实际校验由算子和上游负责。
type UsageLimit struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// VideoDemo 只包含随代码发布的公开演示原片，独立于任务输入和实际产物。
type VideoDemo struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Before      string `json:"before"`
	After       string `json:"after,omitempty"`
}

// TaskExecution 仅供服务端装配连接、填充示例和编译工作节点。
type TaskExecution struct {
	Dependency Dependency
	// ModelField 只填充示例副本，不改写执行输入。
	ModelField string
	// EpisodeVideo 声明由服务端提供单条片段，独立请求仍须填写公网地址。
	EpisodeVideo   bool
	EpisodeMapping EpisodeMapping
}

// EpisodeMapping 声明默认映射之外的结果语义，零值保留普通 JSON 结果。
type EpisodeMapping struct {
	// WindowKind 选择分窗合并规则。空值只允许完整视频。
	WindowKind string
	// Output 指定系统节点的字段名，默认使用合法的算子 ID。
	Output string
	// SingleText 将单元素字符串数组展开成一个文本字段。
	SingleText bool
	// ActionSegments 将摘要中的 segments 写入结果数据集动作轨道。
	ActionSegments bool
	// Reusable 仅供具有稳定执行修订的确定性本地算子声明。
	Reusable bool
}

// ConnectionKind 标识任务声明的工作台连接，零值表示不依赖共享连接。
type ConnectionKind string

const (
	ModelConnection  ConnectionKind = "model"
	LASConnection    ConnectionKind = "las"
	LASArkConnection ConnectionKind = "las_ark"
)

// Dependency 固定单次任务可用的外部依赖；修订不是用户可选的算子版本。
type Dependency struct {
	// Connection 指定实际使用的连接和修订范围。
	Connection ConnectionKind
	// ConfigRevision 隔离不同的外发策略或提示词，变化时重新验证。
	ConfigRevision string
}

// MatchesInputType 对已验证的 JSON 检查顶层类型，不把精确数值解码为浮点数。
func (d TaskDefinition) MatchesInputType(input json.RawMessage) bool {
	data := bytes.TrimSpace(input)
	if len(data) == 0 {
		return false
	}
	kind := d.InputType
	switch data[0] {
	case '{':
		return kind == "object"
	case '[':
		return kind == "array"
	case '"':
		return kind == "string"
	case 't', 'f':
		return kind == "boolean"
	case 'n':
		return kind == "null"
	default:
		return kind == "number" || kind == "integer" && !bytes.ContainsAny(data, ".eE")
	}
}
