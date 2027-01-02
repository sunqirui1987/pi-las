// 本文件集中维护视频标注的公共参数、输出包络及外发规则。
package embodiedcaption

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	// PolicyRevision 标记视频外发规则，变更后需重新验证。
	PolicyRevision = "episode-video-prompts-v5"
	// ExternalData 用于每次外发前的授权确认。
	ExternalData = "视频地址、提示词和标注参数会发送给平台配置的视频模型服务。"
	// InputHint 说明独立调用时的视频来源。
	InputHint = "请填写模型可直接读取的公网 HTTPS 视频直链。标注提示词已内置。"
)

// ExampleResult 按真实回执将结构化示例编码为 JSON 字符串字段。
func ExampleResult(summary string) json.RawMessage {
	var compact json.RawMessage
	if !DecodeSummary(summary, &compact) {
		return nil
	}
	data, err := json.Marshal(InferenceResult{Summary: string(compact)})
	if err != nil {
		panic("视频标注输出示例无法编码")
	}
	return data
}

// Parameters 按文档顺序返回公共字段和当前场景的专属字段。
func Parameters(fields ...operator.Parameter) []operator.Parameter {
	common := []operator.Parameter{
		{
			Name:        "video_url",
			Type:        "string",
			Required:    true,
			Description: "模型可直接读取的公网 HTTPS 视频链接。",
		},
		{
			Name:        "model_name",
			Type:        "string",
			Required:    true,
			Description: "平台连接支持的视频模型名称或 ID。",
		},
		{
			Name:        "query",
			Type:        "string",
			Description: "可选的附加标注要求；省略时使用内置提示词。",
		},
		{
			Name:        "start",
			Type:        "number",
			Description: "原视频开始时间（秒），默认 0。",
		},
		{
			Name:        "end",
			Type:        "number",
			Description: "原视频结束时间（秒），须大于开始时间；省略时到视频末尾。",
		},
		{
			Name:        "fps",
			Type:        "number",
			Description: "每秒采样帧数，范围 1/60 至 10，默认 1。",
		},
		{
			Name:        "media_resolution",
			Type:        "string",
			Description: "分辨率档位：low、medium、high、xhigh。",
		},
		{
			Name:        "reasoning_effort",
			Type:        "string",
			Description: "推理强度：minimal、low、medium、high。",
		},
		{
			Name:        "clip_context",
			Type:        "string",
			Description: "区间上下文长度：medium、long。",
		},
	}
	return append(common, fields...)
}
