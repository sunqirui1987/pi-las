// 本文件为场景执行器绑定输入与输出规则。
package precheck

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// NewTask 绑定本场景的媒体协议、输入校验与成功回执规则。
func NewTask(client *las.Client) operator.TaskExecutor {
	return las.NewTask(client, las.Scenario{
		ID:          ID,
		SampleInput: sampleInput,
		Parse:       parseInput,
		ValidResult: validResult,
	})
}

// sampleInput 只让 LAS 对已验证的正面短片执行基础画质检查。
func sampleInput(address string) (json.RawMessage, error) {
	// video 指明唯一的视频来源，签名链接只参与本次请求编码。
	type video struct {
		Type string `json:"type"`
		URI  string `json:"video_uri"`
	}
	return json.Marshal(struct {
		Inputs []video         `json:"inputs"`
		Checks json.RawMessage `json:"preset_checks"`
	}{
		Inputs: []video{{Type: "input_video", URI: address}},
		Checks: json.RawMessage(`[{"type":"video_basic_v2"}]`),
	})
}
