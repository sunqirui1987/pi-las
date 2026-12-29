// 本文件定义共享视频任务与模型协议实现之间的业务数据。
package embodiedcaption

import "context"

// VideoInference 执行同步推理；视频地址和场景结果由共享任务检查。
type VideoInference interface {
	// Infer 使用本次连接修订，外发前调用 BeforeDispatch；结果不明时不得重试提交。
	Infer(ctx context.Context, call InferenceCall) (InferenceResult, error)
}

// InferenceCall 仅携带推理所需的视频参数、提示词及外发约束。
type InferenceCall struct {
	Workspace          string
	ConnectionRevision string
	Video              Input
	Prompt             string
	// TextOnly 只向模型发送本地统计，不创建空视频附件。
	TextOnly bool
	// BeforeDispatch 在网络请求发出前复核权限并持久化派发标记。
	BeforeDispatch func(context.Context) error
}

// InferenceResult 是各视频算子共用的结果，Summary 由场景校验，视频时长以秒计。
type InferenceResult struct {
	Summary       string       `json:"final_summary"`
	VideoDuration *float64     `json:"video_duration,omitempty"`
	Resolution    string       `json:"resolution,omitempty"`
	TokenUsages   []TokenUsage `json:"token_usages,omitempty"`
}

// TokenUsage 将实际用量归属到本次调用选定的模型。
type TokenUsage struct {
	Model string      `json:"model_name"`
	Usage TokenCounts `json:"token_usage"`
}

// TokenCounts 中的 nil 表示上游未提供计数，指向零表示明确返回零。
type TokenCounts struct {
	Prompt      *int64 `json:"prompt_tokens,omitempty"`
	Completion  *int64 `json:"completion_tokens,omitempty"`
	Total       *int64 `json:"total_tokens,omitempty"`
	Audio       *int64 `json:"audio_tokens,omitempty"`
	Cached      *int64 `json:"cached_tokens,omitempty"`
	CachedStore *int64 `json:"cached_store_tokens,omitempty"`
	CachedAudio *int64 `json:"cached_audio_tokens,omitempty"`
}
