// 本文件定义受理校验和单次调用边界，任务领取与恢复由任务服务负责。
package operator

import (
	"context"
	"encoding/json"
	"errors"
)

// EpisodeValidator 校验省略视频地址的内部输入。
type EpisodeValidator interface {
	// ValidateEpisodeInput 拒绝自填地址并执行原场景校验。
	ValidateEpisodeInput(json.RawMessage) error
}

// TaskExecutor 封装算子的业务规则和一次执行或查询。
type TaskExecutor interface {
	// ValidateInput 用 Go 类型校验输入，不执行网络请求。
	ValidateInput(json.RawMessage) error
	// Submit 返回立即完成的输出，或保存供后续 Poll 使用的上游任务编号。
	Submit(context.Context, TaskCall) (Submission, error)
	// Poll 只查询指定的已有上游任务，不重新发送输入。
	Poll(context.Context, PollCall) (PollResult, error)
}

// PollCall 仅携带原上游编号及连接范围，禁止续查时重发输入。
type PollCall struct {
	Workspace          string
	ConnectionRevision string
	UpstreamID         string
}

// TaskCall 固定本次调用的工作台、连接修订和输入。
type TaskCall struct {
	// SampleVideoURL 仅为 LAS 的公开样例模板提供一次调用所需的限时地址。
	SampleVideoURL string `json:"-"`
	// EpisodeClip 只由内部执行器在派发前提供，不进入任务正文。
	EpisodeClip        []byte
	ClipSeconds        float64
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
