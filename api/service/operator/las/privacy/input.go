// 本文件声明隐私信息打码，实际的视频流、时长、像素与存储授权由 LAS 验证。
package privacy

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// parseInput 区分省略类别和显式空数组，不重写 render=false 或默认值。
func parseInput(data json.RawMessage) (las.Sources, error) {
	var input struct {
		URL        string   `json:"url"`
		Categories []string `json:"categories"`
		Output     string   `json:"output_tos_path"`
		Render     bool     `json:"render"`
		Ratio      *float64 `json:"blur_sigma_ratio"`
	}
	if err := las.Decode(data, &input); err != nil {
		return las.Sources{}, err
	}
	if !las.TOSAddress(input.Output, false) {
		return las.Sources{}, las.Invalid("output_tos_path 必须是可读写的 tos://bucket/path 目录，不含查询参数或片段")
	}
	if input.Ratio != nil && (*input.Ratio <= 0 || *input.Ratio > 0.25) {
		return las.Sources{}, las.Invalid("blur_sigma_ratio 必须大于 0 且不超过 0.25")
	}
	if input.Categories != nil && len(input.Categories) == 0 {
		return las.Sources{}, las.Invalid("categories 至少选择一项")
	}
	seen := make(map[string]bool)
	for _, category := range input.Categories {
		switch category {
		case "document", "shipping_label", "screen", "card", "code", "license_plate":
		default:
			return las.Sources{}, las.Invalid("categories 含不支持的打码类别")
		}
		if seen[category] {
			return las.Sources{}, las.Invalid("categories 不能重复")
		}
		seen[category] = true
	}
	return las.Sources{Addresses: []string{input.URL}}, nil
}
