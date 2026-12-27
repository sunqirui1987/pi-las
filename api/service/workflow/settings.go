package workflow

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// Rename 更新工作流名称，不更改草稿修订或已保存版本。
func (s *WorkflowService) Rename(ctx context.Context, workflowID, name string) (string, error) {
	identity, err := authz.Require(ctx, authz.EditWorkflow)
	if err != nil {
		return "", err
	}
	name, err = workflowName(name)
	if err != nil {
		return "", err
	}
	if err := s.repository.RenameWorkflow(ctx, identity.WorkspaceID, workflowID, name); err != nil {
		return "", err
	}
	return name, nil
}

// Delete 移除工作流入口，保留历史版本与运行引用。
func (s *WorkflowService) Delete(ctx context.Context, workflowID string) error {
	identity, err := authz.Require(ctx, authz.EditWorkflow)
	if err != nil {
		return err
	}
	return s.repository.DeleteWorkflow(ctx, identity.WorkspaceID, workflowID)
}

// workflowName 规范化新建和配置共用的名称，拒绝数据库不能存储的空字符。
func workflowName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 160 {
		return "", domain.Problem("INVALID_INPUT", "name", "工作流名称不能为空且不能超过 160 字节")
	}
	if strings.ContainsRune(name, 0) {
		return "", domain.Problem("INVALID_INPUT", "name", "工作流名称不能包含空字符")
	}
	return name, nil
}
