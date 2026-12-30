// 本文件维护三个视频标注场景共用的输入结构和受理规则。
package embodiedcaption

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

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

// ModelName 统一校验标注和质检请求，默认模型仅用于预填，不在执行时替换用户输入。
func ModelName(value string) (string, error) {
	model := strings.TrimSpace(value)
	if model == "" || model == operator.ExampleModelPlaceholder || strings.ContainsFunc(model, unicode.IsControl) || utf8.RuneCountInString(model) > 128 {
		return "", domain.Problem("INVALID_INPUT", "model_name", "请填写当前连接可用的模型名称或 ID，最多 128 个字符")
	}
	return model, nil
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
	model, err := ModelName(video.ModelName)
	if err != nil {
		return nil, err
	}
	video.ModelName = model
	if episode {
		if video.VideoURL != "" || video.Start != 0 || video.End != nil {
			return nil, domain.Problem("INVALID_INPUT", "video_url", "工作流视频只能来自当前 Episode")
		}
	} else if _, err := modelconnection.MediaHost(video.VideoURL, false); err != nil {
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
