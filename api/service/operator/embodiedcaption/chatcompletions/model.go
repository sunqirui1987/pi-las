// Package chatcompletions 实现当前模型服务使用的 Chat Completions 视频协议。
package chatcompletions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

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

// responseFormat 要求模型生成一个 JSON 对象，字段和业务约束仍由算子校验。
type responseFormat struct {
	Type string `json:"type"`
}

// modelRequest 固定使用一次非流式 Chat Completions。
type modelRequest struct {
	ResponseFormat  responseFormat `json:"response_format"`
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
	content := []inputPart{{Type: "text", Text: call.Prompt}}
	if !call.TextOnly {
		content = append([]inputPart{{Type: "video_url", Video: video}}, content...)
	}
	return modelRequest{
		ResponseFormat:  responseFormat{Type: "json_object"},
		Model:           data.ModelName,
		ReasoningEffort: data.ReasoningEffort,
		Messages:        []modelMessage{{Role: "user", Content: content}},
	}
}

// logModelRequest 记录即将发送的请求结构，仅从实际请求读取方法和长度，不记录业务值或完整 URL。
func logModelRequest(ctx context.Context, request *http.Request, body modelRequest) {
	fields := []string{"model", "response_format.type", "messages[].role", "messages[].content[].type"}
	if body.ReasoningEffort != "" {
		fields = append(fields, "reasoning_effort")
	}
	for _, message := range body.Messages {
		for _, part := range message.Content {
			if part.Text != "" {
				fields = append(fields, "messages[].content[].text")
			}
			if part.Video != nil {
				fields = append(fields, videoRequestFields(*part.Video)...)
			}
		}
	}
	logging.FromContext(ctx).InfoContext(ctx, "operator.upstream_request_started", "operation", "infer",
		slog.Group("request", "method", request.Method, "endpoint", "/chat/completions", "body_bytes", request.ContentLength,
			slog.Group("headers", "content_type", "application/json", "authorization", "[REDACTED]"),
			"body_fields", fields))
}

// videoRequestFields 只列出实际序列化的字段名，隐藏视频地址、样本区间和采样值。
func videoRequestFields(video videoPart) []string {
	const prefix = "messages[].content[].video_url."
	fields := []string{prefix + "url", prefix + "fps"}
	if video.Start != 0 {
		fields = append(fields, prefix+"start")
	}
	if video.End != nil {
		fields = append(fields, prefix+"end")
	}
	if video.MediaResolution != "" {
		fields = append(fields, prefix+"media_resolution")
	}
	return fields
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
	input := requestFor(call)
	payload, err := json.Marshal(input)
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
	logModelRequest(ctx, request, input)
	started := time.Now()
	response, err := m.client.Do(request)
	if err != nil {
		if modelconnection.DeniedAddress(err) {
			return embodiedcaption.InferenceResult{}, modelFailure(errors.Join(modelconnection.Changed(), operator.ErrDispatchFinal), "denied_address", 0)
		}
		if logging.NetworkReason(err) == "timeout" {
			return embodiedcaption.InferenceResult{}, unconfirmedResponse(err, "response_header_timeout", 0,
				"等待模型服务响应超时，平台未收到响应头，因此没有标注结果。未自动重新发起。")
		}
		return embodiedcaption.InferenceResult{}, modelFailure(err, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	result, err := readModelResponse(ctx, response, started)
	if err != nil {
		return embodiedcaption.InferenceResult{}, err
	}
	return result.output(call.Video.ModelName), nil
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
func responseFailure(reason string, status int, message string) error {
	return modelFailure(errors.Join(domain.Problem("OPERATOR_OUTPUT_INVALID", "data", message), operator.ErrDispatchFinal), reason, status)
}

// unconfirmedResponse 描述已派发但无法确认结果的环节，保留底层诊断且禁止自动重发。
func unconfirmedResponse(err error, reason string, status int, message string) error {
	problem := domain.Problem("MODEL_RESULT_UNKNOWN", "", message)
	return modelFailure(errors.Join(problem, err), reason, status)
}

// modelFailure 只附加安全分类，不记录地址、凭证、HTTP 正文或业务数据。
func modelFailure(err error, reason string, status int) error {
	return logging.Diagnose(err, logging.Failure{Component: "video_model", Operation: "infer", Reason: reason, UpstreamStatus: status})
}
