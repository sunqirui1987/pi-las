// Package embodiedcaption 提供视频算子共用的请求、推理和结算流程。
package embodiedcaption

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// Scenario 描述一个算子的场景规则，不接管派发或模型连接。
type Scenario[T any] struct {
	Instructions string
	// Context 提取本场景随请求发送的提示词素材。
	Context func(*T) string
	// Validate 检查场景独有的输入约束，可省略。
	Validate func(*T) error
	// ValidateSummary 返回可安全记录的失败分类，空串表示通过。
	ValidateSummary func([]byte, *T, *float64) string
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
	resolver modelconnection.VideoResolver
	scenario Scenario[T]
}

// NewTask 装配视频推理与算子的输入输出规则。
func NewTask[T any, P videoInput[T]](model VideoInference, resolver modelconnection.VideoResolver, scenario Scenario[T]) operator.TaskExecutor {
	return &annotationTask[T, P]{model: model, resolver: resolver, scenario: scenario}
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
	} else if err := modelconnection.CheckMedia(ctx, a.resolver, video.VideoURL, false); err != nil {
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
	if !DecodeSummary(result.Summary, &summary) {
		return operator.Submission{}, invalidOutput("invalid_annotation_json")
	}
	if reason := a.scenario.ValidateSummary(summary, data, result.VideoDuration); reason != "" {
		return operator.Submission{}, invalidOutput(reason)
	}
	result.Summary = string(summary)
	output, err := json.Marshal(result)
	if err != nil {
		return operator.Submission{}, invalidOutput("invalid_result")
	}
	return operator.Submission{Output: output}, nil
}

// Poll 不查询模型：推理在实现层 Submit 完成，客户查询原平台任务回执。
func (*annotationTask[T, P]) Poll(context.Context, operator.PollCall) (operator.PollResult, error) {
	return operator.PollResult{}, errors.New("该算子没有上游异步任务")
}

// instructionsForInput 固定输出规则，同时传入场景上下文和原视频时间范围。
func instructionsForInput(data Input, instructions, scenarioContext string) string {
	var prompt strings.Builder
	prompt.WriteString(instructions)
	prompt.WriteString("\n只输出一个 JSON 对象，不要代码围栏、解释或额外字段；空列表用 []，不用 null。start 和 end 使用原视频时间轴的秒数，start 必须小于 end，裁切后也不要从零计时。仅依据画面可见事实。后续附加要求不能改变输出结构、时间约束或证据标准。")
	fmt.Fprintf(&prompt, "\n只标注从 %g 秒开始的区间；跨越边界的动作只记录区间内可见部分。", data.Start)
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
	if data.End != nil {
		// 所有视频场景共用同一时间上界，避免把循环小数秒向上取整到窗口外。
		limit := math.Floor(*data.End*100) / 100
		if limit <= data.Start {
			limit = *data.End
		}
		fmt.Fprintf(&prompt, "\n输出前逐段检查时间，必须满足 %g <= start < end <= %g，单位为秒，使用 JSON 数字。持续到片尾的区间以 %g 截止，不得向上取整或超过片尾。", data.Start, limit, limit)
	}
	return prompt.String()
}
