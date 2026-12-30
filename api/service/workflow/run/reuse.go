// 本文件在原发起人的范围内查找产物，持租约复核并固定引用。
package run

import (
	"context"
	"fmt"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow/artifact"
)

// CacheKey 固定缓存的访问范围及一个节点 Episode 的有效输入。
type CacheKey struct {
	Scope       Scope
	NodeID      string
	Episode     int64
	Fingerprint string
}

// findArtifact 只访问同一账号的成功产物，空指纹不可复用。
func (s *Service) findArtifact(
	ctx context.Context,
	scope Scope,
	datasetID string,
	snapshot dataset.ResultSnapshot,
	calls map[int]operatortask.EpisodeCall,
	group, steps []entity.WorkflowRunStep,
) (*entity.WorkflowNodeResult, error) {
	key, err := artifact.Fingerprint(datasetID, snapshot, calls, group, steps)
	if err != nil || key == "" {
		return nil, err
	}
	return s.repo.FindArtifact(ctx, CacheKey{
		Scope:       scope,
		NodeID:      group[0].NodeID,
		Episode:     group[0].Episode,
		Fingerprint: key,
	})
}

// pinDependencies 仅为实际依赖选择产物；缺少任一 Episode 的上游时整次拒绝。
func (s *Service) pinDependencies(ctx context.Context, run Prepared) error {
	steps := run.steps
	for i := 0; i < len(steps); {
		node := steps[i].NodeID
		if node == run.request.TargetNodeID {
			return nil
		}
		missing := 0
		for i < len(steps) && steps[i].NodeID == node {
			group := artifact.Group(steps, i)
			result, err := s.findArtifact(ctx, run.scope, run.request.DatasetID, run.snapshot, run.calls, group, steps)
			if err != nil {
				return err
			}
			if result == nil {
				missing++
			} else if err := artifact.Apply(group, run.calls, result); err != nil {
				return err
			}
			i += len(group)
		}
		if missing > 0 {
			problem := domain.Problem("UPSTREAM_CACHE_MISSING", "target_node_id",
				fmt.Sprintf("上游节点有 %d 条 Episode 尚未计算或输入已变化，请改用「运行至此」", missing))
			problem.NodeID = node
			problem.Affected = missing
			return problem
		}
	}
	return nil
}

// pinnedSteps 返回局部执行计划中由既有产物满足的上游步骤。
func pinnedSteps(steps []entity.WorkflowRunStep, target string) []entity.WorkflowRunStep {
	for index, step := range steps {
		if step.NodeID == target {
			return steps[:index]
		}
	}
	return nil
}

// reuseArtifact 复核当前录制和算子执行修订，在持租约事务内固定产物引用。
func (s *Service) reuseArtifact(
	ctx context.Context,
	row entity.WorkflowRun,
	snapshot dataset.ResultSnapshot,
	group []entity.WorkflowRunStep,
	result *entity.WorkflowNodeResult,
) error {
	first := group[0]
	if err := s.datasets.VerifyWorkflowInput(ctx, row.InputID, snapshot); err != nil {
		return s.stopIfRejected(ctx, row, &first, err)
	}
	err := s.repo.Advance(ctx, row, func(tx context.Context, current *entity.WorkflowRun) error {
		if err := s.datasets.CheckWorkflowBinding(tx, row.InputID, snapshot); err != nil {
			return err
		}
		if err := s.checkReuseQualification(tx, row, group); err != nil {
			return err
		}
		for _, step := range group {
			step.ArtifactID = &result.ID
			step.Status = runCompleted
			if err := s.repo.UpdateStep(tx, step, runPending); err != nil {
				return err
			}
		}
		current.NextAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return s.stopIfRejected(ctx, row, &first, err)
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.node_reused", "node_id", first.NodeID, "episode", first.Episode, "source_run_id", result.RunID)
	return nil
}

// checkReuseQualification 禁止用旧产物绕开当前运行身份、登记和执行修订。
func (s *Service) checkReuseQualification(ctx context.Context, row entity.WorkflowRun, steps []entity.WorkflowRunStep) error {
	if _, err := s.accounts.ResolveWorkspace(ctx, row.Subject, row.WorkspaceID); err != nil {
		return err
	}
	return s.nodes.CheckReuse(ctx, row.WorkspaceID, steps)
}
