package workflow

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// PublishDraft 固化用户确认的草稿修订；仓储加锁后再次核对修订。
func (s *WorkflowService) PublishDraft(ctx context.Context, workflowID string, revision int) (Version, error) {
	if _, err := authz.Require(ctx, authz.PublishWorkflow); err != nil {
		return Version{}, err
	}
	draft, err := s.Draft(ctx, workflowID)
	if err != nil {
		return Version{}, err
	}
	if draft.Revision != revision {
		return Version{}, domain.Problem("CONFLICT", "revision", "草稿已变化，请刷新后重试")
	}
	return s.publish(ctx, workflowID, draft.Graph, revision)
}

// publish 在授权和完整图校验通过后，提交不可变版本。
func (s *WorkflowService) publish(ctx context.Context, workflowID string, graph Graph, revision int) (Version, error) {
	identity, err := authz.Require(ctx, authz.PublishWorkflow)
	if err != nil {
		return Version{}, err
	}
	if _, err := Validate(ctx, graph, s.catalog, true); err != nil {
		return Version{}, err
	}
	return s.repository.InsertVersion(ctx, identity.WorkspaceID, workflowID, graph, revision)
}

// Version 读取指定的不可变版本，不用草稿替代。
func (s *WorkflowService) Version(ctx context.Context, workflowID string, number int) (Version, error) {
	identity, err := authz.Require(ctx, authz.ReadWorkflow)
	if err != nil {
		return Version{}, err
	}
	return s.repository.WorkflowVersion(ctx, identity.WorkspaceID, workflowID, number)
}
