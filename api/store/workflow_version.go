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

// InsertVersion 锁定当前项目的单个草稿来分配版本号；版本和最新指针一起提交。
func (r *WorkflowRepository) InsertVersion(ctx context.Context, projectID, workflowID string, graph workflow.Graph, revision int) (workflow.Version, error) {
	encoded, err := json.Marshal(graph)
	if err != nil {
		return workflow.Version{}, fmt.Errorf("编码工作流版本: %w", err)
	}
	version := workflow.Version{ID: workflowID, Graph: graph}
	err = r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		var draft entity.Workflow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("project = ? AND id = ?", projectID, workflowID).Take(&draft).Error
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
			Project:    projectID,
			WorkflowID: workflowID,
			Version:    version.Number,
			Graph:      encoded,
		}
		if err := tx.Create(&row).Error; err != nil {
			return databaseError("插入工作流版本", err)
		}
		result := tx.Model(&entity.Workflow{}).
			Where("project = ? AND id = ?", projectID, workflowID).
			Update("latest", version.Number)
		return requireWorkflowChange(result, "更新工作流最新版本")
	})
	if err != nil {
		return workflow.Version{}, err
	}
	return version, nil
}

// WorkflowVersion 只读取仍可访问的工作流版本，软删除不清理运行引用的版本行。
func (r *WorkflowRepository) WorkflowVersion(ctx context.Context, projectID, workflowID string, number int) (workflow.Version, error) {
	var row entity.WorkflowVersion
	db := r.database.Session(ctx)
	active := db.Model(&entity.Workflow{}).Select("1").Where("project = ? AND id = ?", projectID, workflowID)
	err := db.
		Where("project = ? AND workflow_id = ? AND version = ?", projectID, workflowID, number).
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
