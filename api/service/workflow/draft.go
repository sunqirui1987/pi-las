package workflow

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// Create 在共享工作空间建立初始修订为 1 的空白草稿。
func (s *WorkflowService) Create(ctx context.Context, name string) (Draft, error) {
	identity, err := authz.Require(ctx, authz.EditWorkflow)
	if err != nil {
		return Draft{}, err
	}
	name, err = workflowName(name)
	if err != nil {
		return Draft{}, err
	}
	draft := Draft{ID: domain.ID("wf_"), Name: name, Revision: 1, Graph: Empty()}
	if err := s.repository.InsertWorkflow(ctx, identity.WorkspaceID, draft); err != nil {
		return Draft{}, err
	}
	return draft, nil
}

// Draft 从当前授权工作台读取可编辑图。
func (s *WorkflowService) Draft(ctx context.Context, workflowID string) (Draft, error) {
	identity, err := authz.Require(ctx, authz.ReadWorkflow)
	if err != nil {
		return Draft{}, err
	}
	return s.repository.Workflow(ctx, identity.WorkspaceID, workflowID)
}

// List 返回当前授权工作台的工作流草稿。
func (s *WorkflowService) List(ctx context.Context) ([]Draft, error) {
	identity, err := authz.Require(ctx, authz.ReadWorkflow)
	if err != nil {
		return nil, err
	}
	return s.repository.Workflows(ctx, identity.WorkspaceID)
}

// SaveDraft 检查连线并按预期修订保存，允许暂存没有配置完整的流程。
func (s *WorkflowService) SaveDraft(ctx context.Context, workflowID string, revision int, graph Graph) (Draft, error) {
	identity, err := authz.Require(ctx, authz.EditWorkflow)
	if err != nil {
		return Draft{}, err
	}
	draft, err := s.repository.Workflow(ctx, identity.WorkspaceID, workflowID)
	if err != nil {
		return Draft{}, err
	}
	if draft.Revision != revision {
		return Draft{}, domain.Problem("CONFLICT", "revision", "草稿已变化，请刷新后重试")
	}
	if _, err := Validate(ctx, graph, s.catalog, false); err != nil {
		return Draft{}, err
	}
	draft.Graph = graph
	draft.Revision++
	if err := s.repository.ReplaceDraft(ctx, identity.WorkspaceID, draft); err != nil {
		return Draft{}, err
	}
	return draft, nil
}
