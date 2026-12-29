// 本文件在任务结算前核对本场景成功结果的必要字段。
package depth

import (
	"encoding/json"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// validResult 核对产物名称和链接，网关不主动下载结果文件。
func validResult(data json.RawMessage) bool {
	var result struct {
		Class     string `json:"clazz"`
		Artifacts []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
			TOS  string `json:"tos_url"`
		} `json:"artifacts"`
	}
	if json.Unmarshal(data, &result) != nil || (result.Class != "" && result.Class != ID) {
		return false
	}
	for _, item := range result.Artifacts {
		if strings.TrimSpace(item.Name) == "" || (item.TOS != "" && !las.TOSAddress(item.TOS, false)) {
			return false
		}
		if _, err := modelconnection.MediaHost(item.URL, false); err != nil {
			return false
		}
	}
	return len(result.Artifacts) > 0
}
