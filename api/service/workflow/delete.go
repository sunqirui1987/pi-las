// 本文件维护工作流定义的删除权限及运行快照的保留边界。
package workflow

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// Delete 允许创建人或管理员删除当前定义，保留已受理运行引用的快照。
func (s *Service) Delete(ctx context.Context, id string) error {
	actor, err := authz.Require(ctx, authz.ManageWorkflow)
	if err != nil {
		return err
	}
	scope := s.db.WithContext(ctx).Model(&entity.WorkflowDefinition{}).
		Where("workspace_id = ? AND id = ? AND revision <> ?", actor.WorkspaceID, id, DeletedRevision)
	if actor.Role != "platform_admin" {
		scope = scope.Where("creator = ?", actor.Subject)
	}
	// 与受理更新同一行，清除当前名称和画布，保留快照外键所需的定义行。
	result := scope.Updates(map[string]any{
		"revision": DeletedRevision,
		"name":     "",
		"graph":    []byte("null"),
	})
	if result.Error != nil {
		return logging.DatabaseError("删除工作流", result.Error)
	}
	if result.RowsAffected != 1 {
		return missingDefinition()
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.deleted", "workspace_id", actor.WorkspaceID,
		"actor_id", actor.Subject, "workflow_id", id)
	return nil
}
