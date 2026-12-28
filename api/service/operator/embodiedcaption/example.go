// 本文件构造三个视频算子共用的输入模板。
package embodiedcaption

import (
	"encoding/json"
	"maps"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// exampleVideoURL 是三个视频标注算子共用的公开双臂清理桌面演示。
const exampleVideoURL = "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4"

// ExampleInput 预填公开视频和场景参数；模型 ID 由平台配置或调用者指定。
func ExampleInput(scenario map[string]any) json.RawMessage {
	fields := map[string]any{
		"video_url":  exampleVideoURL,
		"model_name": operator.ExampleModelPlaceholder,
		"start":      0,
		"fps":        1,
	}
	maps.Copy(fields, scenario)
	raw, err := json.Marshal(fields)
	if err != nil {
		panic("视频算子的静态示例无法编码")
	}
	return raw
}
