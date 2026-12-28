// Package operator 注册代码算子，提供目录及一次业务执行的契约。
package operator

import (
	"context"
	"encoding/json"
	"errors"
)

// Parameter 仅为调用者说明字段用途。实际输入规则由算子自己的 Go 代码维护。
type Parameter struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description"`
}

// TaskSummary 是广场卡片所需的公开信息。
type TaskSummary struct {
	ID          string `json:"operator_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Icon        string `json:"icon,omitempty"`
}

// TaskDefinition 随实现一起声明；登记表只保存 ID，文档和示例以此为准。
type TaskDefinition struct {
	TaskSummary
	// InputType 是 data 的 JSON 类型；Parameters 说明对象内的常用字段。
	InputType     string          `json:"input_type"`
	Parameters    []Parameter     `json:"parameters,omitempty"`
	Example       json.RawMessage `json:"example_input"`
	ExampleOutput json.RawMessage `json:"example_output"`
	InputHint     string          `json:"input_hint,omitempty"`
	OutputHint    string          `json:"output_hint,omitempty"`
	// JSONResultField 说明哪个输出字段是可展开显示的 JSON 文本。
	JSONResultField string `json:"json_result_field,omitempty"`
	// ExternalData 说明将发送给外部服务的内容；空值表示在平台内处理。
	ExternalData   string     `json:"external_data,omitempty"`
	ExternalAction string     `json:"external_action,omitempty"`
	Dependency     Dependency `json:"-"`
	// ModelField 声明可用工作台默认模型填充的示例字段，不改变执行输入。
	ModelField string `json:"-"`
}

// Dependency 固定单次任务可用的外部依赖；修订不是用户可选的算子版本。
type Dependency struct {
	// RequiresModelConnection 将任务绑定到工作台保存的模型连接。
	RequiresModelConnection bool
	// ConfigRevision 隔离不同的外发策略或提示词，变化时重新验证。
	ConfigRevision string
}

// ExampleModelPlaceholder 是提示用户填写实际模型 ID 的示例值。
const ExampleModelPlaceholder = "YOUR_VIDEO_MODEL_ID"

// TaskExecutor 封装算子的业务规则和一次执行或查询。
type TaskExecutor interface {
	// ValidateInput 用 Go 类型校验输入，不执行网络请求。
	ValidateInput(json.RawMessage) error
	// Submit 返回立即完成的输出，或保存供后续 Poll 使用的上游任务编号。
	Submit(context.Context, TaskCall) (Submission, error)
	// Poll 只查询指定的已有上游任务，不重新发送输入。
	Poll(context.Context, string) (PollResult, error)
}

// TaskCall 固定本次调用的工作台、连接修订和输入。
type TaskCall struct {
	Workspace          string
	ConnectionRevision string
	Input              json.RawMessage
	// BeforeDispatch 在外发前复核权限并提交一次性派发标记。
	BeforeDispatch func(context.Context) error
}

// Submission 包含立即输出或上游任务编号，两者互斥。
type Submission struct {
	Output     json.RawMessage
	UpstreamID string
}

// PollResult 表示上游仍在处理，或已经返回业务结果。
type PollResult struct {
	Pending bool
	Output  json.RawMessage
}

// MaxTaskData 限制单份业务 JSON 的字节数。
const MaxTaskData = 512 << 10

// ErrDispatchFinal 表示外部请求已收到明确拒绝或完整但无效的结果，禁止重发该请求。
var ErrDispatchFinal = errors.New("外发请求已明确失败")

// ErrPollRetry 表示查询暂时失败；已持久化的上游编号可在期限内继续查询。
var ErrPollRetry = errors.New("上游查询暂时不可用")
