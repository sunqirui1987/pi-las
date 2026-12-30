// Package result 仅投影允许进入共享标注的业务字段，不公开原始回执和临时媒体地址。
package result

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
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
			selected, err := binding.SelectJSON(raw, field.Path, "json")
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

// Project 让发布检查与实际运行通过同一个纯函数校验投影。
func Project(t operator.WorkflowTemplate, call operatortask.EpisodeCall, data json.RawMessage) (string, error) {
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

// stepOutput 保留算子声明的摘要或完整 JSON，限制单条标注为 64 KiB。
func stepOutput(call operatortask.EpisodeCall, data json.RawMessage) (string, error) {
	invalid := domain.Problem("OPERATOR_OUTPUT_INVALID", "output", "结果缺少有效摘要或超出标注限制")
	data = bytes.TrimSpace(data)
	if !operator.UniqueJSON(data) {
		return "", invalid
	}
	text := string(data)
	if call.Mapping.SingleText {
		var items []*string
		if json.Unmarshal(data, &items) != nil || len(items) != 1 || items[0] == nil {
			return "", invalid
		}
		text = *items[0]
	} else if call.ResultField != "" {
		var fields map[string]json.RawMessage
		var summary *string
		if json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields[call.ResultField], &summary) != nil {
			return "", invalid
		}
		if summary == nil || !operator.UniqueJSON([]byte(*summary)) {
			return "", invalid
		}
		text = *summary
	} else if data[0] == '"' {
		if json.Unmarshal(data, &text) != nil {
			return "", invalid
		}
	}
	if len(text) > 64<<10 || strings.ContainsRune(text, 0) {
		return "", invalid
	}
	return text, nil
}
