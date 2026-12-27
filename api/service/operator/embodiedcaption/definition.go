// 本文件声明具身语义标注的代码版本和画布参数，不处理凭证或调用。
package embodiedcaption

import "github.com/sunqirui1987/pi-las/api/service/operator"

const (
	// ID 标识内置具身语义标注算子。
	ID = "las_embodied_caption"
	// Version 固定输出契约和默认标注逻辑。
	Version = "v1"
	// ModelID 是传给 OpenAI 兼容接口的精确模型 ID。
	ModelID = "doubao-seed-2-1-pro-260628"
	// category 是广场和画布的公开分类。
	category = "具身语义标注"
)

// Definition 声明具身标注的固定版本及调用模型前需要用户了解的数据范围。
func (e *Executor) Definition() operator.Definition {
	return operator.Definition{Dependency: operator.ModelConnection, Public: operator.Version{
		ID: ID, Version: Version, Name: "具身语义标注", Category: category,
		Description: "按 Episode 标注任务描述、动作起止时间与技能标签，保留原始录制并输出新的 LeRobot V3 数据集。模型 ID：" + ModelID + "。",
		Inputs:      map[string]operator.Port{"input": operator.DatasetPort()}, Outputs: map[string]operator.Port{"output": operator.DatasetPort()},
		ExternalData: "每条 Episode 的相机片段将发送给配置的模型服务。",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"camera_key": map[string]any{"type": "string", "title": "相机键", "description": "默认使用头部、正面或唯一相机。其他多机位录制请指定相机键。", "pattern": "^[A-Za-z0-9_.-]{1,128}$", "maxLength": 128},
				"query":      map[string]any{"type": "string", "title": "任务提示词", "x-ui": "prompt", "description": "补充任务和动作切点规则；输出结构保持固定。", "maxLength": 2000},
				"fps":        map[string]any{"type": "number", "title": "模型采样帧率（FPS）", "default": 4, "minimum": 1, "maximum": 10},
			},
		},
	}}
}
