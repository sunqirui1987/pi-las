// 本文件组装并核验同一节点同一录制的完整产物，不选择复用权限。
package artifact

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// Value 是经过适配器验证后允许在本人回执中展示的字段。
type Value struct {
	Field string `json:"field"`
	Type  string `json:"type"`
	Text  string `json:"text"`
}

// Group 返回位置所属的相邻节点 Episode 步骤。
func Group(steps []entity.WorkflowRunStep, index int) []entity.WorkflowRunStep {
	step := steps[index]
	start, end := index, index+1
	for start > 0 && sameGroup(steps[start-1], step) {
		start--
	}
	for end < len(steps) && sameGroup(steps[end], step) {
		end++
	}
	return steps[start:end]
}

// sameGroup 只把同卡片与同 Episode 的步骤归为一个原子产物。
func sameGroup(a, b entity.WorkflowRunStep) bool {
	return a.NodeID == b.NodeID && a.Episode == b.Episode
}

// Apply 将完整产物引用映射到当前步骤的字段，供预检及事务写入使用。
func Apply(group []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall, result *entity.WorkflowNodeResult) error {
	var fields []Value
	if err := json.Unmarshal(result.Outputs, &fields); err != nil {
		return err
	}
	if len(fields) != len(group) {
		return fmt.Errorf("节点产物字段数量与执行计划不一致")
	}
	for index, step := range group {
		field := fields[index]
		if field.Field != step.OutputField || field.Type != calls[step.Position].Output.Type {
			return fmt.Errorf("节点产物字段与执行计划不一致")
		}
	}
	for index, field := range fields {
		group[index].ArtifactID = &result.ID
		group[index].Status = "COMPLETED"
		group[index].OutputText = field.Text
	}
	return nil
}

// New 在最后一步完成时生成该 Episode 的完整产物。
func New(
	row entity.WorkflowRun,
	snapshot dataset.ResultSnapshot,
	calls map[int]operatortask.EpisodeCall,
	group, steps []entity.WorkflowRunStep,
	last entity.WorkflowRunStep,
) (entity.WorkflowNodeResult, error) {
	key, err := Fingerprint(row.InputID, snapshot, calls, group, steps)
	if err != nil {
		return entity.WorkflowNodeResult{}, err
	}
	fields := make([]Value, 0, len(group))
	for _, step := range group {
		if step.Position == last.Position {
			step = last
		}
		fields = append(fields, Value{
			Field: step.OutputField,
			Type:  calls[step.Position].Output.Type,
			Text:  step.OutputText,
		})
	}
	outputs, err := json.Marshal(fields)
	return entity.WorkflowNodeResult{
		WorkspaceID: row.WorkspaceID,
		ID:          domain.ID("out_"),
		RunID:       row.ID,
		NodeID:      last.NodeID,
		Episode:     last.Episode,
		Fingerprint: key,
		Outputs:     outputs,
		CompletedAt: time.Now().UTC(),
	}, err
}
