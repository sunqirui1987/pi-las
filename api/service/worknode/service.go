// Package worknode 将代码声明的算子组合编译为逐条执行的工作节点。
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
	versions  map[Ref]Detail
	latest    map[string]int
	choices   []Summary
}

// NewService 从共享工作台登记的算子派生单步节点，再校验组合声明，不启动执行器。
func NewService(tasks OperatorTasks, registered []operator.TaskDefinition, definitions ...Definition) (*Service, error) {
	s := &Service{
		tasks:     tasks,
		contracts: make(map[string]*operator.WorkflowSchema),
		versions:  make(map[Ref]Detail),
		latest:    make(map[string]int),
	}
	operators := make(map[string]operator.TaskDefinition, len(registered))
	for _, def := range registered {
		if def.Workflow == nil {
			continue
		}
		if _, err := operator.PublishedIDs([]operator.TaskDefinition{def}); err != nil {
			return nil, err
		}
		if _, exists := operators[def.ID]; exists {
			return nil, fmt.Errorf("重复的算子 %s", def.ID)
		}
		switch def.EpisodeMapping.WindowKind {
		case "":
		case "actions", "objects", "sop":
			if !def.EpisodeVideo || (def.EpisodeMapping.WindowKind == "actions") != def.EpisodeMapping.ActionSegments {
				return nil, fmt.Errorf("算子 %s 的视频合并声明与契约不一致", def.ID)
			}
		default:
			return nil, fmt.Errorf("算子 %s 的视频合并规则未知", def.ID)
		}
		if def.EpisodeMapping.Output != "" && !ValidField(def.EpisodeMapping.Output) {
			return nil, fmt.Errorf("算子 %s 的默认输出键无效", def.ID)
		}
		mapping := operatortask.EpisodeCall{
			Mapping:     def.EpisodeMapping,
			ResultField: def.JSONResultField,
		}
		pairs := []operator.ExamplePair{def.ExamplePair}
		for _, example := range def.TestExamples {
			pairs = append(pairs, example.ExamplePair)
		}
		for _, pair := range pairs {
			var name string
			if def.Workflow.ExampleTemplate != nil {
				name = def.Workflow.ExampleTemplate(pair.ExampleInput)
			}
			template, ok := def.Workflow.Template(name)
			if !ok || len(template.Outputs) == 0 {
				return nil, fmt.Errorf("算子 %s 缺少对应的输出声明", def.ID)
			}
			mapping.Output = template.Outputs[0]
			mapping.Template = template.ID
			_, err := projectOutput(template, mapping, pair.ExampleOutput)
			if err != nil {
				return nil, fmt.Errorf("算子 %s 的输出示例无法写入 Episode：%w", def.ID, err)
			}
		}
		s.contracts[def.ID] = def.Workflow
		operators[def.ID] = def
		item := systemNode(def)
		s.versions[item.Ref] = item
		s.latest[item.ID] = item.Version
		s.choices = append(s.choices, item.Summary)
	}
	for _, definition := range definitions {
		if _, exists := s.versions[definition.Ref]; exists {
			return nil, fmt.Errorf("重复的工作节点 %s v%d", definition.ID, definition.Version)
		}
		item, err := compileDefinition(definition, operators)
		if err != nil {
			return nil, fmt.Errorf("工作节点 %s v%d：%w", definition.ID, definition.Version, err)
		}
		s.versions[item.Ref] = item
		s.latest[item.ID] = max(s.latest[item.ID], item.Version)
	}
	// 保持代码中的声明顺序，添加菜单只显示每个节点的最新版本。
	for _, definition := range definitions {
		if definition.Version == s.latest[definition.ID] {
			s.choices = append(s.choices, s.versions[definition.Ref].Summary)
		}
	}
	return s, nil
}

// Ref 唯一定位一个工作节点的代码版本。
type Ref struct {
	ID      string `json:"node_id"`
	Version int    `json:"version"`
}

// Definition 是开发者声明组合节点的入口，不能由画布提交。
type Definition struct {
	Ref
	Name string
	Spec Spec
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

// Get 读取明确版本，浏览时省略版本才选取最新定义。
func (s *Service) Get(ctx context.Context, ref Ref) (Detail, error) {
	if _, err := auth.RequireMember(ctx); err != nil {
		return Detail{}, err
	}
	if ref.Version == 0 {
		ref.Version = s.latest[ref.ID]
	}
	item, ok := s.versions[ref]
	if !ok {
		return Detail{}, domain.Problem("NOT_FOUND", "node_id", "未找到工作节点或版本")
	}
	item.Spec.Steps = slices.Clone(item.Spec.Steps)
	item.Spec.Parameters = slices.Clone(item.Spec.Parameters)
	item.Fields = slices.Clone(item.Fields)
	return item, nil
}
