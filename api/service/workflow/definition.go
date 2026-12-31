// 本文件按工作台与修订管理当前画布，运行使用不可变快照。
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"

	"gorm.io/gorm"
)

// Summary 投影共享流程的名称与创建人。
type Summary struct {
	ID      string `json:"workflow_id"`
	Name    string `json:"name"`
	Creator string `json:"creator"`
}

// Detail 包含共享工作台最后保存的定义。
type Detail struct {
	Summary
	Revision int          `json:"revision"`
	Graph    graph.Canvas `json:"graph"`
}

// Change 描述工作流条件写入。
type Change struct {
	Name     string       `json:"name"`
	Revision int          `json:"revision"`
	Graph    graph.Canvas `json:"graph"`
}

// Get 返回当前工作台最后保存的定义与修订。
func (s *Service) Get(ctx context.Context, id string) (Detail, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Detail{}, err
	}
	row, err := findDefinition(ctx, s.db, actor.WorkspaceID, id)
	if err != nil {
		return Detail{}, err
	}
	item := Detail{Summary: summary(row), Revision: row.Revision}
	if err := json.Unmarshal(row.Graph, &item.Graph); err != nil {
		return Detail{}, err
	}
	return item, nil
}

// Save 验证画布后按原修订保存，允许流程暂未连通。
func (s *Service) Save(ctx context.Context, id string, change Change) (Detail, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Detail{}, err
	}
	payload, err := s.prepareDefinition(ctx, &change)
	if err != nil {
		return Detail{}, err
	}
	var row entity.WorkflowDefinition
	var callbackErr error
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, callbackErr = saveDefinition(ctx, tx, actor, id, change, payload)
		return callbackErr
	})
	if err := logging.DatabaseTransactionError("保存工作流", err, callbackErr); err != nil {
		return Detail{}, err
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.saved", "workspace_id", actor.WorkspaceID, "actor_id", actor.Subject,
		"workflow_id", row.ID, "revision", row.Revision)
	return Detail{Summary: summary(row), Revision: row.Revision, Graph: change.Graph}, nil
}

// prepareDefinition 统一校验手工保存和文件导入的名称、节点版本及参数。
func (s *Service) prepareDefinition(ctx context.Context, change *Change) ([]byte, error) {
	change.Name = strings.TrimSpace(change.Name)
	if change.Name == "" || len([]rune(change.Name)) > 80 || change.Revision < 0 || strings.ContainsRune(change.Name, 0) {
		return nil, domain.Problem("INVALID_INPUT", "name", "请输入不超过 80 字的名称与有效修订")
	}
	if err := graph.ValidateDraft(ctx, &change.Graph, s.nodes); err != nil {
		return nil, err
	}
	return json.Marshal(change.Graph)
}

// saveDefinition 只更新定义字段，不覆盖受理事务维护的快照指针。
func saveDefinition(
	ctx context.Context,
	tx *gorm.DB,
	actor auth.Identity,
	id string,
	change Change,
	payload []byte,
) (entity.WorkflowDefinition, error) {
	row := entity.WorkflowDefinition{
		WorkspaceID: actor.WorkspaceID,
		ID:          domain.ID("flow_"),
		Creator:     actor.Subject,
		Name:        change.Name,
		Revision:    1,
		Graph:       payload,
	}
	if id == "" {
		if change.Revision != 0 {
			return row, RevisionConflict()
		}
		if err := tx.Create(&row).Error; err != nil {
			return row, logging.DatabaseError("创建工作流", err)
		}
	} else {
		var err error
		row, err = findDefinition(ctx, tx, actor.WorkspaceID, id)
		if err != nil {
			return row, err
		}
		if row.Revision != change.Revision {
			return row, RevisionConflict()
		}
		row.Revision++
		row.Name = change.Name
		result := tx.Model(&entity.WorkflowDefinition{}).Where("workspace_id = ? AND id = ? AND revision = ?", actor.WorkspaceID, id, change.Revision).
			Updates(map[string]any{"name": row.Name, "revision": row.Revision, "graph": payload})
		if result.Error != nil {
			return row, logging.DatabaseError("更新工作流", result.Error)
		}
		if result.RowsAffected != 1 {
			return row, RevisionConflict()
		}
	}
	return row, nil
}

// summary 保留原创建人供追溯，共享工作流不按创建人分配维护权限。
func summary(row entity.WorkflowDefinition) Summary {
	return Summary{
		ID:      row.ID,
		Name:    row.Name,
		Creator: row.Creator,
	}
}

// findDefinition 按工作台复合键定位未删除的流程定义。
func findDefinition(ctx context.Context, db *gorm.DB, workspace, id string) (entity.WorkflowDefinition, error) {
	var row entity.WorkflowDefinition
	err := db.WithContext(ctx).Where("workspace_id = ? AND id = ? AND revision <> ?", workspace, id, DeletedRevision).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missingDefinition()
	}
	return row, logging.DatabaseError("读取工作流", err)
}

// Release 按工作台、流程和编号读取不可变运行快照。
func (s *Service) Release(ctx context.Context, workspace, id string, version int) (entity.WorkflowRelease, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return entity.WorkflowRelease{}, err
	}
	if actor.WorkspaceID != workspace {
		return entity.WorkflowRelease{}, missingDefinition()
	}
	var row entity.WorkflowRelease
	err = s.db.WithContext(ctx).Where("workspace_id = ? AND workflow_id = ? AND version = ?", workspace, id, version).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missingDefinition()
	}
	return row, logging.DatabaseError("读取工作流运行快照", err)
}

// missingDefinition 对已删除或工作台范围外的流程返回相同错误。
func missingDefinition() error {
	return domain.Problem("NOT_FOUND", "workflow_id", "未找到工作流")
}

// RevisionConflict 防止旧修订覆盖保存结果或启动运行。
func RevisionConflict() error {
	return domain.Problem("CONFLICT", "revision", "工作流已变化，请重新读取后再试")
}

// ValidateBatch 只接纳已保存且以主输入为唯一来源的完整工作流。
func (s *Service) ValidateBatch(ctx context.Context, id string, revision int) error {
	flow, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if flow.Revision != revision {
		return RevisionConflict()
	}
	plan, err := graph.Compile(ctx, flow.Graph, s.nodes, graph.ModeAll, "")
	if err != nil {
		return err
	}
	if len(plan.Inputs) != 1 || plan.Inputs[0] != graph.InputNode {
		return domain.Problem("INVALID_GRAPH", "workflow_id", "分区作业要求工作流只使用主输入")
	}
	return nil
}
