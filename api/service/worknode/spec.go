// 本文件定义节点可声明的输入映射与平台提供的数据集适配器。
package worknode

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
)

// Spec 描述一个算子的执行步骤，多个算子的顺序由工作流连线决定。
type Spec struct {
	Steps []Step `json:"steps"`
}

// Step 按统一的 run 键读取模板绑定，输出字段由算子声明。
type Step struct {
	Key        string `json:"key"`
	OperatorID string `json:"operator_id"`
	Output     string `json:"output"`
}

// FieldContract 只展示算子自己声明的模板和输出，不通过展示参数推断业务能力。
type FieldContract struct {
	Templates      []operator.WorkflowTemplate `json:"templates"`
	OperatorName   string                      `json:"operator_name"`
	Output         string                      `json:"output"`
	ActionSegments bool                        `json:"action_segments,omitempty"`
}

// Contract 将已发布模板分配给当前步骤，输出键来自算子声明。
func Contract(def operator.TaskDefinition, output string) FieldContract {
	return FieldContract{
		OperatorName:   def.Name,
		Output:         output,
		Templates:      def.Workflow.Templates,
		ActionSegments: def.EpisodeMapping.ActionSegments,
	}
}

// ExecutionRevision 返回允许复用的本地执行修订；修改算子或适配时同步升级。
func ExecutionRevision(def operator.TaskDefinition) string {
	if def.ExternalData != "" || !def.EpisodeMapping.Reusable || def.Dependency.ConfigRevision == "" {
		return ""
	}
	return def.Dependency.ConfigRevision + "/" + def.InputType + "-v2"
}

// systemNode 为已登记算子生成唯一的工作节点。
func systemNode(task operator.TaskDefinition) Detail {
	step := Step{Key: "run", OperatorID: task.ID, Output: task.ID}
	if binding.ValidField(task.EpisodeMapping.Output) {
		step.Output = task.EpisodeMapping.Output
	} else if !binding.ValidField(task.ID) {
		step.Output = "result"
	}
	item := Detail{
		Summary: Summary{
			Ref:   Ref{ID: "system:" + task.ID, Version: task.Workflow.Version},
			Name:  task.Name,
			Steps: 1,
		},
		Spec:   Spec{Steps: []Step{step}},
		Fields: []FieldContract{Contract(task, step.Output)},
	}
	if len(item.Fields[0].Templates) == 0 {
		item.BlockedBy = "算子未声明可用的输入契约"
	} else {
		item.Ready = true
	}
	return item
}
