// 本文件构造三个视频算子共用的输入模板。
package embodiedcaption

import (
	"encoding/json"
	"maps"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// ExampleInput 预填场景参数；调用者提供所选模型可直接读取的视频链接。
func ExampleInput(scenario map[string]any) json.RawMessage {
	fields := map[string]any{
		"video_url":  "",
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
