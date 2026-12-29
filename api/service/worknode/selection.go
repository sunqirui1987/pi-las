// 本文件在公开 JSON 上进行静态字段选择，不执行表达式，不读取凭证、实体或文件。
package worknode

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// validPointer 限制选择路径长度和层数，支持 JSON Pointer 定义的两种转义。
func validPointer(path string) bool {
	if len(path) > 512 || !strings.HasPrefix(path, "/") || strings.Count(path, "/") > 16 {
		return false
	}
	for i := 0; i < len(path); i++ {
		if path[i] == '~' {
			i++
			if i == len(path) || (path[i] != '0' && path[i] != '1') {
				return false
			}
		}
	}
	return true
}

// selectJSON 逐层保留原始数值精度，数组下标必须是标准十进制整数。
func selectJSON(text, path, kind string) (string, error) {
	invalid := domain.Problem("INVALID_INPUT", "select", "当前条目没有所选 JSON 字段或类型不匹配")
	if !validPointer(path) {
		return "", invalid
	}
	raw := json.RawMessage(strings.TrimSpace(text))
	for _, token := range strings.Split(path[1:], "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		if len(raw) == 0 {
			return "", invalid
		}
		switch raw[0] {
		case '{':
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &fields) != nil {
				return "", invalid
			}
			raw = fields[token]
		case '[':
			var values []json.RawMessage
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || strconv.Itoa(index) != token || json.Unmarshal(raw, &values) != nil || index >= len(values) {
				return "", invalid
			}
			raw = values[index]
		default:
			return "", invalid
		}
	}
	if len(raw) == 0 {
		return "", invalid
	}
	if kind != "json" && raw[0] == '"' {
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return "", invalid
		}
		return value, nil
	}
	return string(raw), nil
}
