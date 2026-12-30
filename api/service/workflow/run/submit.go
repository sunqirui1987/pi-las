// 本文件在幂等事务内复核输入与依赖并提交运行。
package run

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
)

// Submit 复核预检身份和录制绑定，在回执事务内保存运行与步骤。
func (s *Service) Submit(ctx context.Context, input Prepared, requestID string) (View, error) {
	scope, err := scopeForRun(ctx, input.scope.Workflow, "")
	if err != nil {
		return View{}, err
	}
	// 直连流程不生成算子步骤，但仍须持有服务端预检固定的录制。
	if scope != input.scope || len(input.snapshot.Samples) == 0 {
		return View{}, domain.Problem("FORBIDDEN", "", "运行预检不适用于当前请求")
	}
	if err := s.datasets.CheckWorkflowBinding(ctx, input.request.DatasetID, input.snapshot); err != nil {
		return View{}, err
	}
	if err := s.nodes.CheckDependencies(ctx, scope.Workspace, input.plan); err != nil {
		return View{}, err
	}
	now := time.Now().UTC()
	row := entity.WorkflowRun{
		WorkspaceID:  scope.Workspace,
		ID:           domain.ID("run_"),
		WorkflowID:   scope.Workflow,
		Subject:      scope.Subject,
		InputID:      input.request.DatasetID,
		Snapshot:     input.payload,
		Revision:     input.request.Revision,
		Mode:         input.request.Mode,
		TargetNodeID: input.request.TargetNodeID,
		RequestID:    requestID,
		Status:       runPending,
		StartedAt:    now,
		NextAt:       now,
		DeadlineAt:   now.Add(runLifetime),
	}
	if input.request.ResumeID != "" {
		row.ResumeID = &input.request.ResumeID
	}
	if input.request.Mode == graph.ModeNode {
		if err := s.checkReuseQualification(ctx, row, pinnedSteps(input.steps, row.TargetNodeID)); err != nil {
			return View{}, err
		}
	}
	for i := range input.steps {
		input.steps[i].WorkspaceID = scope.Workspace
		input.steps[i].RunID = row.ID
		if input.steps[i].ArtifactID != nil {
			input.steps[i].OutputText = ""
		}
	}
	if err := s.repo.Create(ctx, &row, input.request.Revision, input.steps, input.request.Inputs); err != nil {
		return View{}, err
	}
	view := runView(row, nil, nil)
	view.Inputs = input.request.Inputs
	return view, nil
}
