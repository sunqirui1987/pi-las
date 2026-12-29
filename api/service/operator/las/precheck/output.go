// 本文件在任务结算前核对本场景成功结果的必要字段。
package precheck

import (
	"encoding/json"
)

// validResult 核对成功回执的必要字段，不改变上游原文。
func validResult(data json.RawMessage) bool {
	var result struct {
		Presets []json.RawMessage `json:"preset_checks"`
		Custom  []json.RawMessage `json:"custom_checks"`
	}
	return json.Unmarshal(data, &result) == nil && len(result.Presets)+len(result.Custom) > 0
}
