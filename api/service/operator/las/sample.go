// 本文件声明只用于公开 SO-101 短片的 LAS 模板。独立调用仍须自行提供公网媒体。
package las

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// SampleTemplate 沿用场景的输出投影，固定只接收已授权的正面机位。
func SampleTemplate(base operator.WorkflowTemplate) operator.WorkflowTemplate {
	return operator.WorkflowTemplate{
		ID:   "so101_front",
		Name: "SO-101 公开短片 · " + base.Name,
		Inputs: []operator.Field{{
			Path:       "/video",
			Label:      "8 秒片段正面机位（限时 HTTPS 外发）",
			Type:       "video",
			Source:     "camera",
			Required:   true,
			PerEpisode: true,
		}},
		Outputs: base.Outputs,
		Project: base.Project,
	}
}

// ValidateEpisodeInput 禁止借模板指定链接或改写服务端固定的公开样例参数。
func (t *Task) ValidateEpisodeInput(data json.RawMessage) error {
	if t.scenario.SampleInput == nil || string(data) != "{}" {
		return Invalid("公开短片模板只接受已授权的正面机位")
	}
	return nil
}
