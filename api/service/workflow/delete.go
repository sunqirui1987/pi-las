// 本文件维护无运行快照的工作流的删除边界。
package workflow

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

// Delete 只允许维护者删除没有运行快照的工作流。
func (s *Service) Delete(ctx context.Context, id string) error {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return err
	}
	scope := s.db.WithContext(ctx).Model(&entity.WorkflowDefinition{}).
		Where("workspace_id = ? AND id = ?", actor.WorkspaceID, id)
	if actor.Role != "platform_admin" {
		scope = scope.Where("creator = ?", actor.Subject)
	}
	// 将无快照条件放进删除语句，由 PostgreSQL 串行化与运行受理的竞争。
	result := scope.Session(&gorm.Session{}).Where("latest = ?", 0).Delete(&entity.WorkflowDefinition{})
	if result.Error != nil {
		return logging.DatabaseError("删除工作流", result.Error)
	}
	if result.RowsAffected == 1 {
		logging.FromContext(ctx).InfoContext(ctx, "workflow.deleted", "workspace_id", actor.WorkspaceID,
			"actor_id", actor.Subject, "workflow_id", id)
		return nil
	}
	var current entity.WorkflowDefinition
	err = scope.Select("latest").Take(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return missingDefinition()
	}
	if err != nil {
		return logging.DatabaseError("复核工作流删除条件", err)
	}
	return domain.Problem("CONFLICT", "workflow_id", "已有运行快照的工作流不能删除")
}
