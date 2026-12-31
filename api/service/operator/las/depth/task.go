// 本文件为场景执行器绑定输入与输出规则。
package depth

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

// sampleInput 固定单目相对深度、隔帧采样和 480p 输出，不生成标定数据。
func sampleInput(address string) (json.RawMessage, error) {
	return json.Marshal(struct {
		Camera   string          `json:"camera_type"`
		URL      string          `json:"video_url"`
		Template json.RawMessage `json:"template"`
	}{
		Camera:   "monocular",
		URL:      address,
		Template: json.RawMessage(`{"id":"depth","paras":{"depth_mode":"relative","quality":"high","frame_interval":2,"output_resolution":"480p","include_visualization":true}}`),
	})
}
