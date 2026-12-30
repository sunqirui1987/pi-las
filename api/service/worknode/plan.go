// 本文件按单个节点的定义遍历 Episode，固定步骤、输入来源和执行依赖。
package worknode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// Instance 固定当前卡片使用的定义版本及覆盖值，不包含画布布局。
type Instance struct {
	ID         string
	Ref        Ref
	Name       string
	Spec       Spec
	Steps      []StepBinding
	Parameters map[string]json.RawMessage
}

// Plan 只在本次预检中累计结果和按 Episode 隔离的字段位置。
type Plan struct {
	Steps     []entity.WorkflowRunStep
	Calls     map[int]operatortask.EpisodeCall
	positions map[int64]map[string]int
	operators map[string]boundOperator
}

// boundOperator 在同一次预检中只解析一次实现和连接。
type boundOperator struct {
	entry   operator.Registration
	binding operatortask.ExecutionBinding
}

// NewPlan 为已通过运行规模检查的节点准备有序步骤。
func NewPlan(count int) *Plan {
	return &Plan{
		Steps:     make([]entity.WorkflowRunStep, 0, count),
		Calls:     make(map[int]operatortask.EpisodeCall, count),
		positions: make(map[int64]map[string]int),
		operators: make(map[string]boundOperator),
	}
}

// AppendNode 为每条 Episode 按定义顺序固定子任务，仅允许引用本条已有的字段。
func (s *Service) AppendNode(ctx context.Context, workspace string, plan *Plan, node Instance, samples []dataset.PreviewSample) error {
	for _, step := range node.Spec.Steps {
		if _, found := plan.operators[step.OperatorID]; found {
			continue
		}
		entry, binding, err := s.tasks.WorkflowOperator(ctx, workspace, step.OperatorID)
		if err != nil {
			return err
		}
		plan.operators[step.OperatorID] = boundOperator{entry: entry, binding: binding}
	}
	var first *domain.Error
	for _, sample := range samples {
		episode := sample.Episode.Index
		if plan.positions[episode] == nil {
			plan.positions[episode] = make(map[string]int)
		}
		for _, step := range node.Spec.Steps {
			bound := plan.operators[step.OperatorID]
			compiled, call, err := compileStep(node, sample, step, plan.positions[episode], bound.entry, bound.binding, plan.Calls, len(samples) > 1)
			if err != nil {
				var problem *domain.Error
				if errors.As(err, &problem) {
					message := fmt.Sprintf("Episode %d · %s：%s", episode, step.Output, problem.Message)
					if first == nil {
						first = domain.Problem(problem.Code, problem.Field, message)
						first.StepKey = step.Key
						first.Episode = &episode
					}
					if first.StepKey == step.Key && first.Code == problem.Code && first.Field == problem.Field {
						first.Affected++
					}
					break
				}
				return err
			}
			compiled.Position = len(plan.Steps) + 1
			plan.Calls[compiled.Position] = call
			plan.Steps = append(plan.Steps, compiled)
			plan.positions[episode][node.ID+"/"+step.Output] = compiled.Position
		}
	}
	if first != nil {
		return first
	}
	return nil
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
