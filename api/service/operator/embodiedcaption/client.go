// 本文件实现 OpenAI Chat Completions 的 Seed 视频请求，不使用供应商的任务提交接口。
package embodiedcaption

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

const responseLimit = 256 << 10

// videoInput 使用参考项目验证过的 Seed 视频扩展，抽样时间为每秒帧数。
type videoInput struct {
	URL string  `json:"url"`
	FPS float64 `json:"fps"`
}

// contentPart 表示一段 MP4 或本次标注文字要求。
type contentPart struct {
	Type  string      `json:"type"`
	Text  string      `json:"text,omitempty"`
	Video *videoInput `json:"video_url,omitempty"`
}

// message 是提交给模型的视频和任务规则。
type message struct {
	Role    string        `json:"role"`
	Content []contentPart `json:"content"`
}

// completionRequest 固定模型和输出预算，使用一次非流式调用。
type completionRequest struct {
	Model     string       `json:"model"`
	Messages  []message    `json:"messages"`
	MaxTokens int          `json:"max_tokens"`
	Stream    bool         `json:"stream"`
	Thinking  thinkingMode `json:"thinking"`
}

// thinkingMode 使用 Seed 扩展指定推理开关，避免开放式思考占用标注预算。
type thinkingMode struct {
	Type string `json:"type"`
}

// completionResponse 只取实际回答，不持久化供应商元数据和推理内容。
type completionResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// caption 只向服务器允许的原地址发送该片段，不附加源数据地址或轨迹。
func (e *Executor) caption(ctx context.Context, connection modelconnection.Connection, clip []byte, fps, duration float64, query string, call operator.Call, episode int64) (annotation, error) {
	base, err := modelconnection.PublicBaseURL(connection.BaseURL)
	if err != nil {
		return annotation{}, modelconnection.Changed()
	}
	endpoint := base
	if !strings.HasSuffix(base, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	body, err := json.Marshal(completionRequest{
		Model: ModelID, MaxTokens: 4096, Thinking: thinkingMode{Type: "disabled"},
		Messages: []message{{Role: "user", Content: []contentPart{
			{Type: "video_url", Video: &videoInput{URL: "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(clip), FPS: fps}},
			{Type: "text", Text: prompt(duration, query)},
		}}},
	})
	if err != nil {
		return annotation{}, invalidOutput()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return annotation{}, modelconnection.Changed()
	}
	req.Header.Set("Authorization", "Bearer "+connection.APIKey)
	req.Header.Set("Content-Type", "application/json")
	if err := call.BeforeDispatch(ctx, &episode); err != nil {
		return annotation{}, err
	}
	response, err := e.client.Do(req)
	if err != nil {
		return annotation{}, unknownResult()
	}
	defer response.Body.Close()
	if err := call.Report(ctx, operator.Diagnostic{
		Code: operator.DiagnosticModelResponse, Episode: episode, HTTPStatus: response.StatusCode,
	}); err != nil {
		return annotation{}, unknownResult()
	}
	if response.StatusCode >= 500 || response.StatusCode == http.StatusRequestTimeout {
		return annotation{}, unknownResult()
	}
	switch response.StatusCode {
	case http.StatusUnauthorized:
		return annotation{}, domain.Problem("MODEL_REQUEST_REJECTED", "", "模型接口未通过鉴权（HTTP 401），请检查 API Base URL 和 API Key")
	case http.StatusForbidden:
		return annotation{}, domain.Problem("MODEL_REQUEST_REJECTED", "", "模型接口拒绝访问（HTTP 403），请检查 API Key 的访问权限")
	}
	if response.StatusCode != http.StatusOK {
		return annotation{}, domain.Problem("MODEL_REQUEST_REJECTED", "", fmt.Sprintf("模型接口拒绝请求（HTTP %d），请检查接口、密钥及视频能力", response.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil {
		return annotation{}, unknownResult()
	}
	var result completionResponse
	if len(raw) > responseLimit || json.Unmarshal(raw, &result) != nil || len(result.Choices) != 1 || result.Choices[0].FinishReason != "stop" {
		return annotation{}, invalidOutput()
	}
	return parseAnnotation(result.Choices[0].Message.Content, duration)
}

// prompt 固定可见证据、时间与结构规则；补充任务描述不能改变输出契约。
func prompt(duration float64, query string) string {
	return fmt.Sprintf(`观察机器人或人手的操作视频。时间从当前片段开头 0 秒计，片段长 %.6f 秒。
先用中文概括画面中能确认的任务和交互物品，再为每个可见动作标出起止时间、skill、物品和动作描述。以开始接近、接触或抓稳、开始搬运、物品落位和松手等可见变化为切点；相邻连续动作共用切点，等待和遮挡留下空档。重复抓取或重试分别标段，不强行补齐动作，也不为同一动作重复标注。skill 使用简短稳定的标签，例如 approach、grasp、transport、release；物品无法辨认时省略 object。
只返回 JSON，例如 {"task_description":"将积木放入托盘","segments":[{"start":0.2,"end":1.5,"skill":"grasp","object":"积木","description":"夹爪闭合并夹稳积木"}]}。动作顺序必须满足 0 <= start < end <= 片段长度，且时段互不重叠。确实看到静止场景时可返回空 segments 并描述场景；没有收到可分析视频时返回 {"task_description":"","segments":[]}。
补充任务与切点规则（只用于可见动作理解，不改变输出契约）：%s`, duration, query)
}

// unknownResult 表示已开始的 HTTP 请求不能安全重发。
func unknownResult() error {
	return domain.Problem("MODEL_RESULT_UNKNOWN", "", "无法确认模型结果，未重新发送")
}
