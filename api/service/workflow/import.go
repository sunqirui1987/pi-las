// 本文件将只读预览与最终写入分开。提交重新校验原文，所有选中项共用一个事务。
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	"gorm.io/gorm"
)

// ImportChoice 使用从 1 开始的工作流序号，同名条目也能独立选择。
type ImportChoice struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
}

// ImportPreview 只描述结构和依赖，不包含参数值或运行预检结论。
type ImportPreview struct {
	ImportChoice
	Inputs      int    `json:"inputs"`
	Operators   int    `json:"operators"`
	Problem     string `json:"problem,omitempty"`
	Draft       string `json:"draft,omitempty"`
	CheckSource bool   `json:"check_source,omitempty"`
}

// importItem 将可展示的问题与通过保存校验的内容放在同一处，禁止落库未校验的原文。
type importItem struct {
	preview ImportPreview
	change  Change
	payload []byte
}

// inspectImport 格式错误拒绝整份文件，节点依赖或绑定错误只阻止对应画布。
func (s *Service) inspectImport(ctx context.Context, files []string, renames map[int]string) ([]importItem, error) {
	raw, err := unpackFiles(files)
	if err != nil {
		return nil, err
	}
	items := make([]importItem, len(raw))
	for index, data := range raw {
		var def fileDefinition
		item := &items[index]
		item.preview.Number = index + 1
		err := decodeFile(data, &def)
		item.preview.Name = def.Name
		if err != nil {
			if strings.HasPrefix(err.Error(), "json: unknown field") {
				return nil, transferProblem(index, "包含当前格式以外的字段")
			}
			item.preview.Problem = "节点字段类型或绑定格式错误"
			continue
		}
		if def.Graph.Nodes == nil || def.Graph.Edges == nil {
			return nil, transferProblem(index, "缺少画布节点或连线数组")
		}
		if name, ok := renames[index+1]; ok {
			def.Name = name
			encoded, err := json.Marshal(def)
			if err != nil || len(encoded) > MaxDefinitionBytes {
				return nil, transferProblem(index, "改名后超过 128 KiB")
			}
		}
		item.change = Change{Name: def.Name, Graph: def.Graph}
		item.preview.describe(def.Graph)
		item.payload, err = s.prepareDefinition(ctx, &item.change)
		if err != nil {
			var problem *domain.Error
			if !errors.As(err, &problem) {
				return nil, err
			}
			item.preview.Problem = describeProblem(problem, def.Graph)
			continue
		}
		item.preview.Name = item.change.Name
		if _, err := graph.Compile(ctx, item.change.Graph, s.nodes, graph.ModeAll, ""); err != nil {
			var problem *domain.Error
			if !errors.As(err, &problem) {
				return nil, err
			}
			item.preview.Draft = problem.Message
		}
	}
	return items, nil
}

// describeProblem 标识缺失版本对应的实例，错误原文只在所属成员的预览中显示。
func describeProblem(problem *domain.Error, canvas graph.Canvas) string {
	if problem.NodeID == "" {
		return problem.Message
	}
	if problem.Code == "NOT_FOUND" {
		for _, node := range canvas.Nodes {
			if node.ID == problem.NodeID {
				return fmt.Sprintf("节点 %s 缺少 %s v%d，请手动重新选择", node.ID, node.Ref.ID, node.Ref.Version)
			}
		}
	}
	return "节点 " + problem.NodeID + " · " + problem.Message
}

// describe 统计隐式输入与显式附加输入，标记必须在目标数据集核对的来源。
func (p *ImportPreview) describe(canvas graph.Canvas) {
	p.Inputs = 1
	for _, node := range canvas.Nodes {
		switch node.Kind {
		case graph.InputNode:
			p.Inputs++
		case "":
			p.Operators++
		}
		for _, step := range node.Steps {
			for _, b := range step.Bindings {
				if b.Source == "annotation" || b.Source == "episode" || b.Camera != "" {
					p.CheckSource = true
				}
			}
		}
	}
}

// PreviewImport 在当前成员可见的节点目录校验，零写入、零派发。
func (s *Service) PreviewImport(ctx context.Context, files []string) ([]ImportPreview, error) {
	if _, err := auth.RequireMember(ctx); err != nil {
		return nil, err
	}
	items, err := s.inspectImport(ctx, files, nil)
	if err != nil {
		return nil, err
	}
	rows := make([]ImportPreview, len(items))
	for i, item := range items {
		rows[i] = item.preview
	}
	return rows, nil
}

// Import 使用当前登录成员和新编号创建副本，失败时不返回已回滚的编号。
func (s *Service) Import(ctx context.Context, files []string, selection []ImportChoice) ([]Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	if len(selection) == 0 || len(selection) > maxTransferCount {
		return nil, domain.Problem("INVALID_INPUT", "selection", "请选择 1 至 20 条工作流")
	}
	names := make(map[int]string, len(selection))
	for _, choice := range selection {
		if _, exists := names[choice.Number]; exists || choice.Number < 1 || choice.Number > maxTransferCount {
			return nil, domain.Problem("INVALID_INPUT", "selection", "工作流序号无效或重复")
		}
		names[choice.Number] = choice.Name
	}
	items, err := s.inspectImport(ctx, files, names)
	if err != nil {
		return nil, err
	}
	for _, choice := range selection {
		if choice.Number > len(items) || items[choice.Number-1].preview.Problem != "" {
			return nil, transferProblem(choice.Number-1, "无法导入，请重新检查名称和节点配置")
		}
	}
	created := make([]Summary, 0, len(selection))
	var callbackErr error
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, choice := range selection {
			item := items[choice.Number-1]
			row, err := saveDefinition(ctx, tx, actor, "", item.change, item.payload)
			if err != nil {
				problem := domain.Problem("IMPORT_ROLLED_BACK", "selection", fmt.Sprintf("第 %d 项写入失败，本次未创建任何工作流。", choice.Number))
				callbackErr = errors.Join(problem, err)
				return callbackErr
			}
			created = append(created, summary(row))
		}
		return nil
	})
	if err := logging.DatabaseTransactionError("批量创建工作流", err, callbackErr); err != nil {
		return nil, err
	}
	// 只在整个批次提交后记录新编号，日志不包含文件名、参数和用户填写的名称。
	for _, row := range created {
		logging.FromContext(ctx).InfoContext(ctx, "workflow.imported", "workspace_id", actor.WorkspaceID,
			"actor_id", actor.Subject, "workflow_id", row.ID, "count", len(created))
	}
	return created, nil
}
