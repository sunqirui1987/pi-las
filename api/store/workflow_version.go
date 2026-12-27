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
	"gorm.io/gorm/clause"
)

// InsertVersion 锁定当前工作台的单个草稿来分配版本号；版本和最新指针一起提交。
func (r *WorkflowRepository) InsertVersion(ctx context.Context, workspaceID, workflowID string, graph workflow.Graph, revision int) (workflow.Version, error) {
	encoded, err := json.Marshal(graph)
	if err != nil {
		return workflow.Version{}, fmt.Errorf("编码工作流版本: %w", err)
	}
	version := workflow.Version{ID: workflowID, Graph: graph}
	err = r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		var draft entity.Workflow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("workspace_id = ? AND id = ?", workspaceID, workflowID).Take(&draft).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return notFound("workflow_id")
		}
		if err != nil {
			return databaseError("锁定工作流版本序号", err)
		}
		if revision > 0 && draft.Revision != revision {
			return domain.Problem("CONFLICT", "revision", "草稿已变化，请刷新后重试")
		}

		version.Number = draft.Latest + 1
		row := entity.WorkflowVersion{
			WorkspaceID: workspaceID,
			WorkflowID:  workflowID,
			Version:     version.Number,
			Graph:       encoded,
		}
		if err := tx.Create(&row).Error; err != nil {
			return databaseError("插入工作流版本", err)
		}
		result := tx.Model(&entity.Workflow{}).
			Where("workspace_id = ? AND id = ?", workspaceID, workflowID).
			Update("latest", version.Number)
		return requireWorkflowChange(result, "更新工作流最新版本")
	})
	if err != nil {
		return workflow.Version{}, err
	}
	return version, nil
}

// WorkflowVersion 只读取仍可访问的工作流版本，软删除不清理运行引用的版本行。
func (r *WorkflowRepository) WorkflowVersion(ctx context.Context, workspaceID, workflowID string, number int) (workflow.Version, error) {
	var row entity.WorkflowVersion
	db := r.database.Session(ctx)
	active := db.Model(&entity.Workflow{}).Select("1").Where("workspace_id = ? AND id = ?", workspaceID, workflowID)
	err := db.
		Where("workspace_id = ? AND workflow_id = ? AND version = ?", workspaceID, workflowID, number).
		Where("EXISTS (?)", active).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return workflow.Version{}, notFound("workflow_version")
	}
	if err != nil {
		return workflow.Version{}, databaseError("读取工作流版本", err)
	}
	version := workflow.Version{ID: row.WorkflowID, Number: row.Version}
	if err := json.Unmarshal(row.Graph, &version.Graph); err != nil {
		return workflow.Version{}, fmt.Errorf("解码工作流版本: %w", err)
	}
	return version, nil
}
