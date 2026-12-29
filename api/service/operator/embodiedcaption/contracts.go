// 本文件维护视频算子共享的参数说明和示例包络；它们只用于接入页面。
package embodiedcaption

import (
	"encoding/json"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// ExampleResult 把内层 JSON 文本包装成接口实际返回的字段。
func ExampleResult(summary string) json.RawMessage {
	return json.RawMessage("{\"final_summary\":" + strconv.Quote(summary) + "}")
}

// videoPolicyRevision 标记当前外发规则，变化后需要重新验证。
const videoPolicyRevision = "episode-video-prompts-v3"

// Definition 填写视频算子的共享展示信息和服务端连接要求。
func Definition(id, name, description, summary string) operator.TaskDefinition {
	return operator.TaskDefinition{
		TaskSummary:     operator.TaskSummary{ID: id, Name: name, Description: description, Category: "视频理解", Icon: "video"},
		InputType:       "object",
		EpisodeVideo:    true,
		Parameters:      videoParameters(),
		OutputHint:      summary,
		JSONResultField: "final_summary",
		ModelField:      "model_name",
		ExternalData:    "视频地址、提示词和标注参数会发送给平台配置的视频模型服务。",
		ExternalAction:  "发送并运行",
		Dependency:      operator.Dependency{RequiresModelConnection: true, ConfigRevision: videoPolicyRevision},
	}
}

// videoParameters 以阅读顺序列出通用字段；取值范围由视频实现校验。
func videoParameters() []operator.Parameter {
	return []operator.Parameter{
		{Name: "video_url", Type: "string", Required: true, Description: "模型可直接读取的公网 HTTPS 视频链接。"},
		{Name: "model_name", Type: "string", Required: true, Description: "平台连接支持的视频模型名称或 ID。"},
		{Name: "query", Type: "string", Description: "可选的附加标注要求；省略时使用内置提示词。"},
		{Name: "start", Type: "number", Description: "原视频开始时间（秒），默认 0。"},
		{Name: "end", Type: "number", Description: "原视频结束时间（秒），须大于开始时间；省略时到视频末尾。"},
		{Name: "fps", Type: "number", Description: "每秒采样帧数，范围 1/60 至 10，默认 1。"},
		{Name: "media_resolution", Type: "string", Description: "分辨率档位：low、medium、high、xhigh。"},
		{Name: "reasoning_effort", Type: "string", Description: "推理强度：minimal、low、medium、high。"},
		{Name: "clip_context", Type: "string", Description: "区间上下文长度：medium、long。"},
	}
}
