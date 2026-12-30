// 本文件由候选 SOP 标注算子声明可绑定输入、对外结果和业务语义。
package soptimeline

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// workflowSchema 固定候选 SOP 标注的字段顺序、默认来源和可供下游选择的结果路径。
func workflowSchema() *operator.WorkflowSchema {
	inputs := append(embodiedcaption.VideoFields(),
		operator.Field{
			Path:    "/query",
			Label:   "附加要求",
			Type:    "string",
			Max:     16000,
			Accepts: "actions.v1",
			Convert: promptFromActions,
		},
		operator.Field{
			Path:     "/candidates",
			Label:    "候选 SOP",
			Type:     "array",
			Item:     "string",
			Source:   "episode",
			Select:   "/tasks",
			Required: true,
			Min:      1,
			Max:      128,
			Validate: checkCandidates,
		},
	)
	outputs := []operator.Field{
		{Label: "候选 SOP 标注结果", Type: "object", Semantic: "sop.v1"},
		{
			Path:     "/segments",
			Label:    "SOP 分段",
			Type:     "array",
			Item:     "object",
			Semantic: "sop_segments.v1",
			Required: true,
		},
	}
	return &operator.WorkflowSchema{
		Version: 2,
		Templates: []operator.WorkflowTemplate{{
			ID:      "run",
			Name:    "候选 SOP 标注",
			Inputs:  inputs,
			Outputs: outputs,
		}},
	}
}

// promptFromActions 仅将已验证且按当前窗口裁剪的上游摘要作为提示，保留用户单独填写的业务参数。
func promptFromActions(raw json.RawMessage) (json.RawMessage, error) {
	return json.Marshal(string(raw))
}

// checkCandidates 在其他字段仍依赖上游时也能提前拒绝无效候选。
func checkCandidates(raw json.RawMessage) error {
	var data input
	if err := json.Unmarshal(raw, &data.Candidates); err != nil {
		return err
	}
	return validateCandidates(&data)
}
