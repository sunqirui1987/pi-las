// Package worknode 根据算子自己的工作流契约生成节点并适配逐条执行。
package worknode

import (
	"context"
	"fmt"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// OperatorTasks 只允许工作节点按已登记实现提交和查询内部任务。
type OperatorTasks interface {
	// WorkflowOperator 固定算子实现和当前工作台的依赖。
	WorkflowOperator(context.Context, string, string) (operator.Registration, operatortask.ExecutionBinding, error)
	// SubmitWorkflow 将当前 Episode 的一步登记在父运行事务中。
	SubmitWorkflow(context.Context, operatortask.TaskSubmit, string) (operatortask.TaskReceipt, error)
	// PollWorkflow 读取原任务已结算的回执，不再派发。
	PollWorkflow(context.Context, operatortask.TaskPoll) (operatortask.TaskReceipt, error)
}

// Service 只保存启动时校验过的节点版本，实际执行仍逐次检查任务权限和依赖。
type Service struct {
	contracts map[string]*operator.WorkflowSchema
	tasks     OperatorTasks
	nodes     map[string]Detail
	choices   []Summary
}

// NewService 只为已声明工作流契约的算子生成节点，不额外注册业务组合。
func NewService(tasks OperatorTasks, registered []operator.TaskDefinition) (*Service, error) {
	s := &Service{
		tasks:     tasks,
		contracts: make(map[string]*operator.WorkflowSchema),
		nodes:     make(map[string]Detail),
	}
	for _, def := range registered {
		if def.Workflow == nil {
			continue
		}
		if _, exists := s.contracts[def.ID]; exists {
			return nil, fmt.Errorf("重复的算子 %s", def.ID)
		}
		if err := checkOperator(def); err != nil {
			return nil, err
		}
		item := systemNode(def)
		s.contracts[def.ID] = def.Workflow
		s.nodes[item.ID] = item
		s.choices = append(s.choices, item.Summary)
	}
	return s, nil
}

// Ref 唯一定位一个工作节点的代码版本。
type Ref struct {
	ID      string `json:"node_id"`
	Version int    `json:"version"`
}

// Summary 为添加菜单和画布提供显示信息。
type Summary struct {
	Ref
	Name      string `json:"name"`
	Ready     bool   `json:"ready"`
	Steps     int    `json:"step_count"`
	BlockedBy string `json:"blocked_by,omitempty"`
}

// Detail 包含固定版本的步骤和对应的数据集输入输出契约。
type Detail struct {
	Summary
	Spec   Spec            `json:"spec"`
	Fields []FieldContract `json:"fields"`
}

// List 返回当前工作台可选择的节点，不暴露内部切片。
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	if _, err := auth.RequireMember(ctx); err != nil {
		return nil, err
	}
	return slices.Clone(s.choices), nil
}

// Get 读取明确版本，省略版本时读取已登记的当前契约。
func (s *Service) Get(ctx context.Context, ref Ref) (Detail, error) {
	if _, err := auth.RequireMember(ctx); err != nil {
		return Detail{}, err
	}
	item, ok := s.nodes[ref.ID]
	if !ok || (ref.Version != 0 && item.Version != ref.Version) {
		return Detail{}, domain.Problem("NOT_FOUND", "node_id", "未找到工作节点或版本")
	}
	item.Spec.Steps = slices.Clone(item.Spec.Steps)
	item.Fields = slices.Clone(item.Fields)
	return item, nil
}
