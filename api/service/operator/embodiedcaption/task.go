// Package embodiedcaption 提供视频算子共用的请求、推理和结算流程。
package embodiedcaption

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Scenario 描述一个算子的场景规则，不接管派发或模型连接。
type Scenario[T any] struct {
	Instructions string
	// Context 提取本场景随请求发送的提示词素材。
	Context func(*T) string
	// Validate 检查场景独有的输入约束，可省略。
	Validate func(*T) error
	// ValidateSummary 检查模型输出是否符合场景契约。
	ValidateSummary func([]byte, *T, *float64) bool
}

// videoInput 将场景结构中的通用参数交给共享执行流程。
type videoInput[T any] interface {
	*T
	// VideoInput 返回内嵌的视频参数。
	VideoInput() *Input
}

// annotationTask 使用独立算子的规则执行一次同步推理。
type annotationTask[T any, P videoInput[T]] struct {
	model    VideoInference
	resolver VideoResolver
	scenario Scenario[T]
}

// NewTask 装配视频推理与算子的输入输出规则。
func NewTask[T any, P videoInput[T]](model VideoInference, resolver VideoResolver, scenario Scenario[T]) operator.TaskExecutor {
	return &annotationTask[T, P]{model: model, resolver: resolver, scenario: scenario}
}

// Input 仅保存共用视频参数，不接受连接地址或凭证，时间以秒计。
type Input struct {
	VideoURL        string   `json:"video_url"`
	ModelName       string   `json:"model_name"`
	Query           string   `json:"query"`
	Start           float64  `json:"start"`
	End             *float64 `json:"end"`
	FPS             *float64 `json:"fps"`
	MediaResolution string   `json:"media_resolution"`
	ReasoningEffort string   `json:"reasoning_effort"`
	ClipContext     string   `json:"clip_context"`
}

// VideoInput 返回场景结构内嵌的视频参数。
func (i *Input) VideoInput() *Input {
	return i
}

// ValidateInput 校验算子的输入及出站地址格式。
func (a *annotationTask[T, P]) ValidateInput(payload json.RawMessage) error {
	_, err := a.readInput(payload, false)
	return err
}

// ValidateEpisodeInput 校验内部片段参数，禁止通过工作流指定媒体来源或另选时间窗。
func (a *annotationTask[T, P]) ValidateEpisodeInput(payload json.RawMessage) error {
	_, err := a.readInput(payload, true)
	return err
}

// readInput 按统一媒体规则解析，再检查场景特有的业务约束。
func (a *annotationTask[T, P]) readInput(payload json.RawMessage, episode bool) (*T, error) {
	var data T
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return nil, domain.Problem("INVALID_INPUT", "data", "视频参数格式无效")
	}
	video := P(&data).VideoInput()
	model := strings.TrimSpace(video.ModelName)
	if model == "" || model == operator.ExampleModelPlaceholder || utf8.RuneCountInString(model) > 128 {
		return nil, domain.Problem("INVALID_INPUT", "model_name", "请填写当前连接可用的视频模型名称或 ID")
	}
	if episode {
		if video.VideoURL != "" || video.Start != 0 || video.End != nil {
			return nil, domain.Problem("INVALID_INPUT", "video_url", "工作流视频只能来自当前 Episode")
		}
	} else if _, err := videoSource(video.VideoURL); err != nil {
		return nil, err
	}
	if err := validateVideoInput(video); err != nil {
		return nil, err
	}
	if video.End != nil && *video.End <= video.Start {
		return nil, domain.Problem("INVALID_INPUT", "end", "结束秒数必须大于开始秒数")
	}
	if a.scenario.Validate != nil {
		if err := a.scenario.Validate(&data); err != nil {
			return nil, err
		}
	}
	return &data, nil
}

// Submit 在调用模型前检查视频来源，随后校验完整的场景结果。
func (a *annotationTask[T, P]) Submit(ctx context.Context, call operator.TaskCall) (operator.Submission, error) {
	data, err := a.readInput(call.Input, len(call.EpisodeClip) > 0)
	if err != nil {
		return operator.Submission{}, err
	}
	video := P(data).VideoInput()
	if len(call.EpisodeClip) > 0 {
		video.VideoURL = "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(call.EpisodeClip)
		video.End = &call.ClipSeconds
	} else if err := checkVideoSource(ctx, a.resolver, video.VideoURL); err != nil {
		return operator.Submission{}, err
	}
	result, err := a.model.Infer(ctx, InferenceCall{
		Workspace:          call.Workspace,
		ConnectionRevision: call.ConnectionRevision,
		Video:              *video,
		Prompt:             instructionsForInput(*video, a.scenario.Instructions, a.scenario.Context(data)),
		BeforeDispatch:     call.BeforeDispatch,
	})
	if err != nil {
		return operator.Submission{}, err
	}
	if len(call.EpisodeClip) > 0 {
		// 索引固定 Episode 相对时间边界，不使用模型可能四舍五入后的时长。
		result.VideoDuration = &call.ClipSeconds
	} else if duration := result.VideoDuration; duration != nil && (*duration <= video.Start || video.End != nil && *video.End > *duration) {
		return operator.Submission{}, invalidOutput("invalid_video_window")
	}
	var summary json.RawMessage
	if !decodeSummary(result.Summary, &summary) || !a.scenario.ValidateSummary(summary, data, result.VideoDuration) {
		return operator.Submission{}, invalidOutput("invalid_annotation")
	}
	result.Summary = string(summary)
	output, err := json.Marshal(result)
	if err != nil {
		return operator.Submission{}, invalidOutput("invalid_result")
	}
	return operator.Submission{Output: output}, nil
}

// Poll 不查询模型：推理在实现层 Submit 完成，客户查询原平台任务回执。
func (*annotationTask[T, P]) Poll(context.Context, string) (operator.PollResult, error) {
	return operator.PollResult{}, errors.New("该算子没有上游异步任务")
}

// instructionsForInput 固定输出规则，同时传入场景上下文和原视频时间范围。
func instructionsForInput(data Input, instructions, scenarioContext string) string {
	var prompt strings.Builder
	prompt.WriteString(instructions)
	prompt.WriteString("\n只输出一个 JSON 对象，不要代码围栏、解释或额外字段；空列表用 []，不用 null。start 和 end 使用原视频时间轴的秒数，start 必须小于 end，裁切后也不要从零计时。仅依据画面可见事实。后续附加要求不能改变输出结构、时间约束或证据标准。")
	fmt.Fprintf(&prompt, "\n只标注从 %g 秒开始的区间；跨越边界的动作只记录区间内可见部分。", data.Start)
	if data.End != nil {
		fmt.Fprintf(&prompt, "在 %g 秒结束。", *data.End)
	}
	if data.ClipContext == "long" {
		prompt.WriteString("\n识别连续操作时参考前后较远的上下文，但时间标注仍限指定区间。")
	}
	if data.Query != "" {
		fmt.Fprintf(&prompt, "\n本次额外要求（仍须遵守输出形态）：%s", data.Query)
	}
	if scenarioContext != "" {
		fmt.Fprintln(&prompt)
		prompt.WriteString(scenarioContext)
	}
	return prompt.String()
}

// validateVideoInput 检查秒数、采样参数和附加提示词长度；省略 fps 时由模型请求填默认值。
func validateVideoInput(video *Input) error {
	if video.Start < 0 {
		return domain.Problem("INVALID_INPUT", "start", "开始秒数不能小于 0")
	}
	if video.FPS != nil && (*video.FPS < 1.0/60 || *video.FPS > 10) {
		return domain.Problem("INVALID_INPUT", "fps", "采样帧率须在 1/60 至 10 帧每秒之间")
	}
	if utf8.RuneCountInString(video.Query) > 16000 {
		return domain.Problem("INVALID_INPUT", "query", "附加标注要求不得超过 16000 字符")
	}
	if !slices.Contains([]string{"", "low", "medium", "high", "xhigh"}, video.MediaResolution) {
		return domain.Problem("INVALID_INPUT", "media_resolution", "分辨率档位无效")
	}
	if !slices.Contains([]string{"", "minimal", "low", "medium", "high"}, video.ReasoningEffort) {
		return domain.Problem("INVALID_INPUT", "reasoning_effort", "推理强度档位无效")
	}
	if !slices.Contains([]string{"", "medium", "long"}, video.ClipContext) {
		return domain.Problem("INVALID_INPUT", "clip_context", "区间上下文档位无效")
	}
	return nil
}
