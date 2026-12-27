package store

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

// RenameWorkflow 只更新当前工作台中尚未删除的工作流名称。
func (r *WorkflowRepository) RenameWorkflow(ctx context.Context, workspaceID, workflowID, name string) error {
	result := r.database.Session(ctx).Model(&entity.Workflow{}).
		Where("workspace_id = ? AND id = ?", workspaceID, workflowID).
		Update("name", name)
	return requireActiveWorkflow(result, "更新工作流名称")
}

// DeleteWorkflow 设置删除时间；行级更新与保存草稿、分配版本在同一行上互斥。
func (r *WorkflowRepository) DeleteWorkflow(ctx context.Context, workspaceID, workflowID string) error {
	result := r.database.Session(ctx).
		Where("workspace_id = ? AND id = ?", workspaceID, workflowID).
		Delete(&entity.Workflow{})
	return requireActiveWorkflow(result, "删除工作流")
}

// requireActiveWorkflow 统一隐藏已删除和跨工作台的工作流。
func requireActiveWorkflow(result *gorm.DB, operation string) error {
	if result.Error != nil {
		return databaseError(operation, result.Error)
	}
	if result.RowsAffected != 1 {
		return notFound("workflow_id")
	}
	return nil
}
