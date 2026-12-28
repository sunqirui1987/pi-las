// Package chatcompletions 实现当前模型服务使用的 Chat Completions 视频协议。
package chatcompletions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// Connections 只提供本次任务固定修订的服务端凭证。
type Connections interface {
	// Connection 在凭证已轮换时拒绝返回新的连接。
	Connection(context.Context, string, string) (modelconnection.Connection, error)
}

// VideoModel 通过受控 HTTPS 连接执行一次同步视频推理。
type VideoModel struct {
	connections Connections
	client      *http.Client
}

// NewVideoModel 装配固定修订的凭证来源和 HTTP 传输。
func NewVideoModel(connections Connections, client *http.Client) *VideoModel {
	return &VideoModel{connections: connections, client: client}
}

// videoPart 描述视频扩展字段，时间以秒计，采样以帧每秒计。
type videoPart struct {
	URL             string   `json:"url"`
	FPS             float64  `json:"fps"`
	Start           float64  `json:"start,omitempty"`
	End             *float64 `json:"end,omitempty"`
	MediaResolution string   `json:"media_resolution,omitempty"`
}

// inputPart 表示一次推理中的视频引用或文本要求。
type inputPart struct {
	Type  string     `json:"type"`
	Video *videoPart `json:"video_url,omitempty"`
	Text  string     `json:"text,omitempty"`
}

// modelMessage 组合本次视频内容和标注指令。
type modelMessage struct {
	Role    string      `json:"role"`
	Content []inputPart `json:"content"`
}

// modelRequest 固定使用一次非流式 Chat Completions。
type modelRequest struct {
	Model           string         `json:"model"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	Messages        []modelMessage `json:"messages"`
}

// videoMetadata 只在模型服务真实提供源视频属性时使用。
type videoMetadata struct {
	Duration *float64 `json:"duration"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// promptUsage 是常见的输入明细；缺失的计数在结果中省略。
type promptUsage struct {
	Audio       *int64 `json:"audio_tokens,omitempty"`
	Cached      *int64 `json:"cached_tokens,omitempty"`
	CachedStore *int64 `json:"cached_store_tokens,omitempty"`
	CachedAudio *int64 `json:"cached_audio_tokens,omitempty"`
}

// modelUsage 读取 Chat Completions 提供的总量及输入细目。
type modelUsage struct {
	embodiedcaption.TokenCounts
	Details *promptUsage `json:"prompt_tokens_details"`
}

// modelChoice 使用完整结束的唯一文本回复，不接受截断或工具调用。
type modelChoice struct {
	FinishReason string `json:"finish_reason"`
	Message      struct {
		Content string `json:"content"`
	} `json:"message"`
}

// modelResponse 只读取标注所需的字段，不携带模型服务编号或错误正文。
type modelResponse struct {
	Choices []modelChoice  `json:"choices"`
	Usage   *modelUsage    `json:"usage"`
	Video   *videoMetadata `json:"video_metadata"`
}

// requestFor 将视频参数和标注指令转换为一次非流式请求。
func requestFor(call embodiedcaption.InferenceCall) modelRequest {
	data := call.Video
	fps := 1.0
	if data.FPS != nil {
		fps = *data.FPS
	}
	video := &videoPart{
		URL:             data.VideoURL,
		FPS:             fps,
		Start:           data.Start,
		End:             data.End,
		MediaResolution: data.MediaResolution,
	}
	return modelRequest{
		Model:           data.ModelName,
		ReasoningEffort: data.ReasoningEffort,
		Messages: []modelMessage{{Role: "user", Content: []inputPart{
			{Type: "video_url", Video: video},
			{Type: "text", Text: call.Prompt},
		}}},
	}
}

// Infer 准备固定地址和凭证，持久化派发标记后只做一次模型调用。
func (m *VideoModel) Infer(ctx context.Context, call embodiedcaption.InferenceCall) (embodiedcaption.InferenceResult, error) {
	connection, err := m.connections.Connection(ctx, call.Workspace, call.ConnectionRevision)
	if err != nil {
		return embodiedcaption.InferenceResult{}, err
	}
	base, err := modelconnection.PublicBaseURL(connection.BaseURL)
	if err != nil {
		return embodiedcaption.InferenceResult{}, modelconnection.Changed()
	}
	payload, err := json.Marshal(requestFor(call))
	if err != nil {
		return embodiedcaption.InferenceResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return embodiedcaption.InferenceResult{}, modelconnection.Changed()
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+connection.APIKey)
	if err := call.BeforeDispatch(ctx); err != nil {
		return embodiedcaption.InferenceResult{}, err
	}
	response, err := m.client.Do(request)
	if err != nil {
		if modelconnection.DeniedAddress(err) {
			return embodiedcaption.InferenceResult{}, modelFailure(errors.Join(modelconnection.Changed(), operator.ErrDispatchFinal), "denied_address", 0)
		}
		return embodiedcaption.InferenceResult{}, modelFailure(err, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	logging.FromContext(ctx).InfoContext(ctx, "operator.upstream_response", "operation", "infer", "upstream_status", response.StatusCode)
	if response.StatusCode >= 500 || response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusAccepted {
		return embodiedcaption.InferenceResult{}, modelFailure(errors.New("模型未返回明确结果"), "upstream_status", response.StatusCode)
	}
	if response.StatusCode != http.StatusOK {
		return embodiedcaption.InferenceResult{}, modelFailure(errors.Join(operator.ErrDispatchFinal, modelRejection(response.StatusCode)), "upstream_rejected", response.StatusCode)
	}
	const maxResponse = 768 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		return embodiedcaption.InferenceResult{}, modelFailure(err, "response_read", response.StatusCode)
	}
	var result modelResponse
	if len(body) > maxResponse || json.Unmarshal(body, &result) != nil || len(result.Choices) != 1 || result.Choices[0].FinishReason != "stop" {
		return embodiedcaption.InferenceResult{}, responseFailure("invalid_model_response", response.StatusCode)
	}
	return result.output(call.Video.ModelName), nil
}

// modelRejection 只按上游 HTTP 状态提供排查方向，不引用可能含凭证或样本的错误正文。
func modelRejection(status int) error {
	var message string
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		message = "请检查大模型配置的 API Key，以及该账号是否有权调用所填模型。"
	case http.StatusNotFound:
		message = "请核对大模型配置的 Base URL 和 model_name，并确认模型服务提供 Chat Completions 接口。"
	case http.StatusTooManyRequests:
		message = "模型服务达到调用限制，请检查配额或稍后再试。"
	case http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		message = "请换成服务支持的短视频格式和大小，确认视频直链可由模型读取。"
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		message = "请确认所选模型支持视频输入，并核对视频链接、编码格式和采样参数。"
	default:
		message = "请联系管理员按任务 ID 检查模型连接和上游状态。"
	}
	return domain.Problem("OPERATOR_FAILED", "", fmt.Sprintf("模型服务拒绝请求（HTTP %d）。%s", status, message))
}

// output 仅发布服务明确返回的元数据，不猜测缺失值。
func (r modelResponse) output(modelName string) embodiedcaption.InferenceResult {
	output := embodiedcaption.InferenceResult{Summary: r.Choices[0].Message.Content}
	if r.Video != nil {
		output.VideoDuration = r.Video.Duration
		if r.Video.Width > 0 && r.Video.Height > 0 {
			output.Resolution = fmt.Sprintf("%dx%d", r.Video.Width, r.Video.Height)
		}
	}
	if r.Usage != nil {
		counts := r.Usage.TokenCounts
		if details := r.Usage.Details; details != nil {
			counts.Audio = knownCount(counts.Audio, details.Audio)
			counts.Cached = knownCount(counts.Cached, details.Cached)
			counts.CachedStore = knownCount(counts.CachedStore, details.CachedStore)
			counts.CachedAudio = knownCount(counts.CachedAudio, details.CachedAudio)
		}
		output.TokenUsages = []embodiedcaption.TokenUsage{{Model: modelName, Usage: counts}}
	}
	return output
}

// knownCount 优先使用显式返回的顶层值，否则采用输入计数明细。
func knownCount(primary, detail *int64) *int64 {
	if primary != nil {
		return primary
	}
	return detail
}

// responseFailure 表示收到明确但不符合协议的模型结果。
func responseFailure(reason string, status int) error {
	return modelFailure(errors.Join(domain.Problem("OPERATOR_OUTPUT_INVALID", "data", "模型输出不符合算子契约"), operator.ErrDispatchFinal), reason, status)
}

// modelFailure 只附加安全分类，不记录地址、凭证、HTTP 正文或业务数据。
func modelFailure(err error, reason string, status int) error {
	return logging.Diagnose(err, logging.Failure{Component: "video_model", Operation: "infer", Reason: reason, UpstreamStatus: status})
}
