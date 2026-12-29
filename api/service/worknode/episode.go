// 本文件按算子声明从一条公开索引生成默认输入，不读取录制对象或其他 Episode。
package worknode

import (
	"encoding/json"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// EpisodeInput 返回步骤要持久化的值；视频正文只能在派发时由后台按修订读取。
func EpisodeInput(sample dataset.PreviewSample, def operator.TaskDefinition) (string, error) {
	if def.EpisodeVideo {
		return "", nil
	}
	episode := sample.Episode
	switch def.InputType {
	case "string", "number", "integer":
		return strconv.FormatInt(episode.Index, 10), nil
	case "null":
		return "null", nil
	case "array":
		if episode.Tasks == nil {
			return "[]", nil
		}
		data, err := json.Marshal(episode.Tasks)
		return string(data), err
	case "object":
		data, err := json.Marshal(episode)
		if err != nil || len(def.Parameters) == 0 {
			return string(data), err
		}
		// 同名投影只使用公开 JSON，避免把存储引用或未声明字段带入调用。
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return "", err
		}
		values := make(map[string]json.RawMessage)
		for _, parameter := range def.Parameters {
			if value, ok := fields[parameter.Name]; ok {
				values[parameter.Name] = value
			} else if parameter.Required {
				return "", domain.Problem("INVALID_INPUT", "source", "缺少字段 "+parameter.Name+"，请绑定完整 JSON")
			}
		}
		data, err = json.Marshal(values)
		return string(data), err
	default:
		return "", domain.Problem("INVALID_INPUT", "source", "请绑定符合算子类型的固定值、参数或已有结果")
	}
}
