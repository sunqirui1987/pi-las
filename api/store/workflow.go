package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"gorm.io/gorm"
)

// WorkflowRepository 按工作台读写草稿和不可变版本；图是否合法由上层服务判断。
type WorkflowRepository struct {
	database *Database
}

var _ workflow.Repository = (*WorkflowRepository)(nil)

// NewWorkflowRepository 使用入口装配的数据库，不创建独立连接池。
func NewWorkflowRepository(database *Database) *WorkflowRepository {
	return &WorkflowRepository{database: database}
}

// InsertWorkflow 插入一个新的空草稿或模板副本。
func (r *WorkflowRepository) InsertWorkflow(ctx context.Context, workspaceID string, draft workflow.Draft) error {
	graph, err := json.Marshal(draft.Graph)
	if err != nil {
		return fmt.Errorf("编码新建草稿: %w", err)
	}
	row := entity.Workflow{
		WorkspaceID: workspaceID,
		ID:          draft.ID,
		Name:        draft.Name,
		Revision:    draft.Revision,
		Graph:       graph,
	}
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		db := r.database.Session(ctx)
		if err := db.Create(&row).Error; err != nil {
			return databaseError("插入工作流草稿", err)
		}
		return nil
	})
}

// Workflow 从当前工作台读取草稿，不暴露其他工作台是否有同名资源。
func (r *WorkflowRepository) Workflow(ctx context.Context, workspaceID, workflowID string) (workflow.Draft, error) {
	var row entity.Workflow
	err := r.database.Session(ctx).
		Where("workspace_id = ? AND id = ?", workspaceID, workflowID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return workflow.Draft{}, notFound("workflow_id")
	}
	if err != nil {
		return workflow.Draft{}, databaseError("读取工作流", err)
	}
	return decodeDraft(row)
}

// Workflows 仅列出当前工作台的草稿，按名称和标识稳定排序。
func (r *WorkflowRepository) Workflows(ctx context.Context, workspaceID string) ([]workflow.Draft, error) {
	var rows []entity.Workflow
	if err := r.database.Session(ctx).Where("workspace_id = ?", workspaceID).
		Order("name ASC").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, databaseError("列出工作流", err)
	}
	drafts := make([]workflow.Draft, 0, len(rows))
	for _, row := range rows {
		draft, err := decodeDraft(row)
		if err != nil {
			return nil, err
		}
		drafts = append(drafts, draft)
	}
	return drafts, nil
}

// ReplaceDraft 使用旧修订作更新条件，防止并发操作覆盖较新的草稿。
func (r *WorkflowRepository) ReplaceDraft(ctx context.Context, workspaceID string, draft workflow.Draft) error {
	graph, err := json.Marshal(draft.Graph)
	if err != nil {
		return fmt.Errorf("编码草稿: %w", err)
	}
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		db := r.database.Session(ctx)
		result := db.Model(&entity.Workflow{}).
			Where("workspace_id = ? AND id = ? AND revision = ?", workspaceID, draft.ID, draft.Revision-1).
			Select("revision", "graph").Updates(entity.Workflow{Revision: draft.Revision, Graph: graph})
		return requireWorkflowChange(result, "更新草稿修订")
	})
}

// decodeDraft 将持久化图转换为领域对象，损坏时显式失败。
func decodeDraft(row entity.Workflow) (workflow.Draft, error) {
	draft := workflow.Draft{
		ID:       row.ID,
		Name:     row.Name,
		Revision: row.Revision,
		Latest:   row.Latest,
	}
	if err := json.Unmarshal(row.Graph, &draft.Graph); err != nil {
		return workflow.Draft{}, fmt.Errorf("解码工作流图: %w", err)
	}
	return draft, nil
}

// notFound 不区分资源不存在与属于其他工作台。
func notFound(field string) error {
	return domain.Problem("NOT_FOUND", field, "资源不存在")
}

// requireWorkflowChange 检查工作台内的条件更新恰好命中一个工作流。
func requireWorkflowChange(result *gorm.DB, operation string) error {
	if result.Error != nil {
		return databaseError(operation, result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "revision", "状态已变化，请刷新后重试")
	}
	return nil
}
