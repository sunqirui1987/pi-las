// Package taskqueue 从共享持久队列领取任务，限制同一网关内的执行并发。
package taskqueue

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

const (
	claimBudget = 5 * time.Second
	idleDelay   = 300 * time.Millisecond
)

// ClaimedTask 表示一条已提交租约的任务；两项均空表示没有就绪任务。
type ClaimedTask struct {
	Operator *entity.OperatorTask
	Workflow *entity.WorkflowRun
}

// Repository 从同一个队列原子取得至多一条任务。
type Repository interface {
	// Claim 仅在租约提交成功后返回已领取的任务。
	Claim(context.Context, string) (ClaimedTask, error)
}

// OperatorRunner 只推进已领取的算子任务。
type OperatorRunner interface {
	// RunClaimed 执行一次提交、查询或恢复结算。
	RunClaimed(context.Context, *entity.OperatorTask)
}

// WorkflowRunner 只推进已领取的工作流运行。
type WorkflowRunner interface {
	// RunClaimed 推进一个检查点并在等待下一次执行时释放租约。
	RunClaimed(context.Context, *entity.WorkflowRun)
}

// Pool 让两类任务共用固定数量的执行协程。
type Pool struct {
	repository  Repository
	operators   OperatorRunner
	workflows   WorkflowRunner
	concurrency int
}

// NewPool 装配已校验的并发配置，不在构造时领取任务。
func NewPool(repository Repository, operators OperatorRunner, workflows WorkflowRunner, concurrency int) *Pool {
	return &Pool{repository: repository, operators: operators, workflows: workflows, concurrency: concurrency}
}

// Serve 启动固定数量的 worker。取消后停止领单，并等待已领取的操作退出。
func (p *Pool) Serve(ctx context.Context) {
	logger := logging.FromContext(ctx)
	logger.InfoContext(ctx, "task_queue.started", "workspace_id", domain.WorkspaceID, "concurrency", p.concurrency)
	var workers sync.WaitGroup
	for index := range p.concurrency {
		worker := logging.WithLogger(ctx, logger.With("worker", index+1))
		workers.Go(func() { p.serveWorker(worker) })
	}
	workers.Wait()
	logger.InfoContext(ctx, "task_queue.stopped", "workspace_id", domain.WorkspaceID)
}

// serveWorker 有就绪任务时继续领单；队空或数据库故障时暂停查询。
func (p *Pool) serveWorker(ctx context.Context) {
	for ctx.Err() == nil {
		processed, err := p.ProcessOne(ctx)
		if err != nil && ctx.Err() == nil {
			err = logging.DiagnoseIfMissing(err, logging.Failure{Component: "task_queue", Operation: "claim", Reason: "claim_failed"})
			logger := logging.FromContext(ctx).With("workspace_id", domain.WorkspaceID)
			logger.LogAttrs(ctx, slog.LevelError, "task_queue.claim_failed", logging.ErrorAttrs(err)...)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(idleDelay):
		}
	}
}

// ProcessOne 领取并推进至多一条任务；领取失败才返回错误，结算由业务执行器负责。
func (p *Pool) ProcessOne(ctx context.Context) (bool, error) {
	claim, cancel := context.WithTimeout(ctx, claimBudget)
	task, err := p.repository.Claim(claim, domain.WorkspaceID)
	cancel()
	if err != nil {
		return false, err
	}
	if ctx.Err() != nil {
		// 取消如果恰好赶上领取事务提交，保留租约供重启接管，避免开始新的外部操作。
		return false, ctx.Err()
	}
	switch {
	case task.Operator != nil:
		p.operators.RunClaimed(ctx, task.Operator)
	case task.Workflow != nil:
		p.workflows.RunClaimed(ctx, task.Workflow)
	default:
		return false, nil
	}
	return true, nil
}
