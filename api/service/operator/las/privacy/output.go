// 本文件在任务结算前核对本场景成功结果的必要字段。
package privacy

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// validResult 核对成功回执的必要字段，不改变上游原文。
func validResult(data json.RawMessage) bool {
	var result struct {
		Media string          `json:"media_type"`
		Path  json.RawMessage `json:"output_tos_path"`
		JSON  string          `json:"result_json"`
	}
	if json.Unmarshal(data, &result) != nil || result.Media != "video" || !las.TOSAddress(result.JSON, false) {
		return false
	}
	// 仅检测时上游必须显式返回 null，缺失媒体字段视为输出无效。
	if string(result.Path) == "null" {
		return true
	}
	var mediaPath string
	return json.Unmarshal(result.Path, &mediaPath) == nil && las.TOSAddress(mediaPath, false)
}
