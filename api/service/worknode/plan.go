// 本文件按单个节点的定义遍历 Episode，固定步骤、输入来源和执行依赖。
package worknode

import (
	"context"
	"errors"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
	"github.com/sunqirui1987/pi-las/api/service/worknode/video"
)

// Instance 固定当前卡片使用的定义版本及覆盖值，不包含画布布局。
type Instance struct {
	ID    string
	Ref   Ref
	Name  string
	Spec  Spec
	Steps []binding.Step
}

// Plan 只在本次预检中累计结果和按 Episode 隔离的字段位置。
type Plan struct {
	// Batch 在计划编译结束后统一切分长视频。
	video.Batch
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
		Batch: video.Batch{
			Steps: make([]entity.WorkflowRunStep, 0, count),
			Calls: make(map[int]operatortask.EpisodeCall, count),
		},
		positions: make(map[int64]map[string]int),
		operators: make(map[string]boundOperator),
	}
}

// AppendNode 为每条 Episode 按定义顺序固定子任务，仅允许引用本条已有的字段。
func (s *Service) AppendNode(ctx context.Context, workspace string, plan *Plan, node Instance, samples []dataset.PreviewSample) error {
	if len(node.Spec.Steps) != 1 {
		return domain.Problem("INVALID_INPUT", "steps", "工作节点必须对应一个算子")
	}
	step := node.Spec.Steps[0]
	bound, found := plan.operators[step.OperatorID]
	if !found {
		entry, state, err := s.tasks.WorkflowOperator(ctx, workspace, step.OperatorID)
		if err != nil {
			return err
		}
		bound = boundOperator{entry: entry, binding: state}
		plan.operators[step.OperatorID] = bound
	}
	var first *domain.Error
	for _, sample := range samples {
		episode := sample.Episode.Index
		if plan.positions[episode] == nil {
			plan.positions[episode] = make(map[string]int)
		}
		compiled, call, err := compileStep(node, sample, step, plan.positions[episode], bound.entry, bound.binding, plan.Calls, len(samples) > 1)
		if err != nil {
			var problem *domain.Error
			if !errors.As(err, &problem) {
				return err
			}
			if first == nil {
				message := fmt.Sprintf("Episode %d · %s：%s", episode, node.Name, problem.Message)
				first = domain.Problem(problem.Code, problem.Field, message)
				first.StepKey = step.Key
				first.Episode = &episode
			}
			if first.Code == problem.Code && first.Field == problem.Field {
				first.Affected++
			}
			continue
		}
		compiled.Position = len(plan.Steps) + 1
		plan.Calls[compiled.Position] = call
		plan.Steps = append(plan.Steps, compiled)
		plan.positions[episode][node.ID+"/"+step.Output] = compiled.Position
	}
	if first != nil {
		return first
	}
	return nil
}

// Selection 无覆盖值时使用算子模板默认输入。
func (n Instance) Selection(step Step) binding.Step {
	for _, item := range n.Steps {
		if item.Key == step.Key {
			return item
		}
	}
	return binding.Step{Key: step.Key}
}
