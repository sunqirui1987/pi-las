// 本文件在任务结算前核对本场景成功结果的必要字段。
package depth

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// validResult 核对产物名称和链接，网关不主动下载结果文件。
func validResult(data json.RawMessage) bool {
	var result struct {
		Count     *int   `json:"frame_count"`
		Class     string `json:"clazz"`
		Artifacts []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"artifacts"`
	}
	if json.Unmarshal(data, &result) != nil || result.Count != nil && *result.Count <= 0 || (result.Class != "" && result.Class != ID) {
		return false
	}
	for _, item := range result.Artifacts {
		if !validArtifactName(item.Name) {
			return false
		}
		if _, err := modelconnection.MediaHost(item.URL, false); err != nil {
			return false
		}
	}
	return len(result.Artifacts) > 0
}
