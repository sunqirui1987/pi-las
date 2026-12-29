// 本文件定义场景输入、附加提示词和受理规则。
package soptimeline

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// input 只接收通用视频字段和候选 SOP 时序标注的专属参数。
type input struct {
	embodiedcaption.Input
	Candidates []string `json:"candidates"`
}

// promptContext 将本场景输入交给模型，共用提示词边界由视频执行器控制。
func promptContext(data *input) string {
	candidates, err := json.Marshal(data.Candidates)
	if err != nil {
		panic("候选字符串清单无法编码")
	}
	return "候选 SOP 清单：" + string(candidates)
}

// validateCandidates 拒绝空清单、空白描述与重复项；候选文本原样交给模型。
func validateCandidates(data *input) error {
	if len(data.Candidates) == 0 || len(data.Candidates) > 128 {
		return domain.Problem("INVALID_INPUT", "candidates", "请提供 1 至 128 条候选描述")
	}
	seen := make(map[string]bool, len(data.Candidates))
	for _, candidate := range data.Candidates {
		if strings.TrimSpace(candidate) == "" || strings.TrimSpace(candidate) != candidate || utf8.RuneCountInString(candidate) > 1000 || seen[candidate] {
			return domain.Problem("INVALID_INPUT", "candidates", "候选描述须非空、首尾无空白、不重复且每条最多 1000 字符")
		}
		seen[candidate] = true
	}
	return nil
}
