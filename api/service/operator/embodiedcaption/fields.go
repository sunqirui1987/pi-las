// 本文件只提供片段与模型字段构造函数，各场景在自己的 schema.go 中选择和组合。
package embodiedcaption

import "github.com/sunqirui1987/pi-las/api/service/operator"

// VideoFields 的首个机位由页面明确展示，服务端只按同条授权解析。
func VideoFields() []operator.Field {
	return []operator.Field{
		{
			Path:       "/video",
			Label:      "视频机位",
			Type:       "video",
			Source:     "camera",
			Required:   true,
			PerEpisode: true,
		},
		ModelField(),
	}
}

// ModelField 允许选择默认模型或显式填写模型编号。
func ModelField() operator.Field {
	return operator.Field{
		Path:     "/model_name",
		Label:    "模型",
		Type:     "string",
		Source:   "default_model",
		Required: true,
		Min:      1,
		Max:      128,
	}
}
