// 本文件仅投影允许进入共享标注的业务字段，不公开原始回执和临时媒体地址。
package worknode

import (
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// checkOutput 对示例和真实投影复用输出类型检查，文本不按首字符猜测类型。
func checkOutput(t operator.WorkflowTemplate, text string) error {
	raw := text
	if t.Outputs[0].Type == "string" {
		encoded, err := json.Marshal(text)
		if err != nil {
			return err
		}
		raw = string(encoded)
	}
	for _, field := range t.Outputs {
		value := raw
		if field.Path != "" {
			selected, err := selectJSON(raw, field.Path, "json")
			if err != nil {
				if field.Required {
					return err
				}
				continue
			}
			value = selected
		}
		if !field.Check([]byte(value)) {
			return errors.New("结果字段类型不一致：" + field.Path)
		}
	}
	return nil
}

// projectOutput 让发布检查与实际运行通过同一个纯函数校验投影。
func projectOutput(t operator.WorkflowTemplate, call operatortask.EpisodeCall, data json.RawMessage) (string, error) {
	if t.Project != nil {
		projected, err := t.Project(t.ID, data)
		if err != nil {
			return "", err
		}
		data = projected
	}
	// 先核对原生类型，避免把恰好形似 JSON 的字符串误认成结构化结果。
	if call.ResultField == "" && !call.Mapping.SingleText && !t.Outputs[0].Check(data) {
		return "", errors.New("结果根类型不符合契约")
	}
	text, err := stepOutput(call, data)
	if err != nil {
		return "", err
	}
	return text, checkOutput(t, text)
}
