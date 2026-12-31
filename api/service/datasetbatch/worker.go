// 本文件每次只推进一个目录页或一个分区阶段，已提交运行不因服务重启而重发。
package datasetbatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const (
	Scan          = "SCAN"
	Import        = "IMPORT"
	Convert       = "CONVERT"
	Submit        = "SUBMIT"
	Poll          = "POLL"
	Export        = "EXPORT"
	Done          = "DONE"
	LeaseDuration = 6 * time.Minute
)

// Job 的进度仅在 Commit 成功后对外可见。
type Job struct {
	Batch    entity.DatasetBatch
	Part     entity.DatasetPartition
	Children []string
	Delay    time.Duration
}

// Serve 每个网关可并发领取不同分区，停机取消在途读取，未结算租约由下一网关接管。
func (s *Service) Serve(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		ok, err := s.Advance(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logging.FromContext(ctx).LogAttrs(ctx, slog.LevelError, "dataset.partition_worker_failed", logging.ErrorAttrs(err)...)
		}
		if ok && err == nil {
			timer.Reset(0)
		} else {
			timer.Reset(time.Second)
		}
	}
}

// Advance 所有云端读取都在回执事务外完成。领取后重新解析发起人的当前权限。
func (s *Service) Advance(ctx context.Context) (bool, error) {
	job, err := s.repo.Claim(ctx)
	if err != nil || job == nil {
		return false, err
	}
	original := job.Part
	logger := logging.FromContext(ctx).With("workspace_id", job.Batch.WorkspaceID, "batch_id", job.Batch.ID, "position", original.Position, "phase", original.Phase)
	work, cancel := context.WithTimeout(ctx, LeaseDuration-time.Minute)
	defer cancel()
	actor, err := s.accounts.ResolveWorkspace(work, job.Batch.Subject, job.Batch.WorkspaceID)
	var commit CommitWork
	if err == nil {
		ctx = auth.WithIdentity(ctx, actor)
		work = auth.WithIdentity(work, actor)
		commit, err = s.prepare(work, job)
		if err == nil {
			_, err = s.accounts.ResolveWorkspace(work, job.Batch.Subject, job.Batch.WorkspaceID)
		}
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	// 业务拒绝会回滚整个登记或受理事务。重新使用原租约单独登记失败，数据库故障保留给接管。
	if err == nil {
		err = s.repo.Commit(ctx, job, commit)
		if err == nil {
			if job.Part.Phase != original.Phase || original.Phase == Scan && job.Delay == 0 {
				logger.InfoContext(ctx, "dataset.partition_committed", "next", job.Part.Phase, "run_id", job.Part.RunID, "partitions", len(job.Children))
			}
			return true, nil
		}
		var problem *domain.Error
		if !errors.As(err, &problem) {
			logger.LogAttrs(ctx, slog.LevelError, "dataset.partition_commit_failed", logging.ErrorAttrs(err)...)
			return true, err
		}
	}
	job.Part = original
	job.Children = nil
	job.Part.Failure = "PROCESSING_FAILED"
	var problem *domain.Error
	if errors.As(err, &problem) {
		job.Part.Failure = problem.Code
	}
	// 同一发起人的同一工作流只有一个在途名额。排队分区不得接管其他分区的运行编号。
	if original.Phase == Submit && job.Part.Failure == "WORKFLOW_ACTIVE" {
		job.Part.Failure = ""
		job.Delay = 5 * time.Second
	}
	if saveErr := s.repo.Commit(ctx, job, nil); saveErr != nil {
		logger.LogAttrs(ctx, slog.LevelError, "dataset.partition_commit_failed", logging.ErrorAttrs(saveErr)...)
		return true, saveErr
	}
	if job.Part.Failure != "" {
		logger.LogAttrs(ctx, slog.LevelWarn, "dataset.partition_failed", logging.ErrorAttrs(err)...)
	}
	return true, nil
}

// ready 在登记就绪后决定是否有下游工作流。
func (job *Job) ready() {
	job.Part.Phase = Done
	if job.Batch.Workflow != "" {
		job.Part.Phase = Submit
	}
}

// prepare 仅返回提交所需的小型检查点，绝不把文件写进数据库。
func (s *Service) prepare(ctx context.Context, job *Job) (CommitWork, error) {
	part := &job.Part
	batch := job.Batch
	loc := storage.Location{
		ConnectionID: batch.ConnectionID,
		Bucket:       batch.Bucket,
		Prefix:       part.Prefix,
	}
	switch part.Phase {
	case Scan:
		// 最多积压不到两页未结算分区，避免长期转换或工作流运行期间反复轮询海量检查点。
		if batch.Total-batch.Completed-batch.Failed >= 100 {
			job.Delay = 5 * time.Second
			return nil, nil
		}
		page, err := s.datasets.Directories(ctx, loc, part.Marker)
		if err != nil {
			return nil, err
		}
		if len(page.Prefixes) > 100 || page.Marker != "" && page.Marker == part.Marker {
			return nil, domain.Problem("INVALID_INPUT", "marker", "目录分页异常")
		}
		for _, prefix := range page.Prefixes {
			child, ok := strings.CutPrefix(prefix, loc.Prefix)
			if !ok || len(child) < 2 || !strings.HasSuffix(child, "/") || strings.Contains(strings.TrimSuffix(child, "/"), "/") || !storage.ValidKey(strings.TrimSuffix(prefix, "/")) {
				return nil, storage.NoReadRoute()
			}
		}
		job.Children = page.Prefixes
		part.Marker = page.Marker
		if page.Marker == "" {
			part.Phase = Done
		}
	case Import:
		name := fmt.Sprintf("%s-%s-%d", batch.Name, batch.ID, part.Position)
		prepared, check, err := s.datasets.PreparePartition(ctx, name, loc)
		if err != nil {
			return nil, err
		}
		part.Revision = check.Revision
		part.Bytes = check.Bytes
		part.Episodes = int64(check.Episodes)
		if check.Format == entity.DatasetFormat {
			job.ready()
		} else {
			part.Phase = Convert
		}
		return func(tx context.Context) error {
			id, err := s.datasets.CommitImport(tx, prepared)
			part.DatasetID = id
			return err
		}, nil
	case Convert:
		item, err := s.datasets.Detail(ctx, part.DatasetID)
		if err != nil {
			return nil, err
		}
		if item.Location != loc || item.Conversion != nil && item.Conversion.Revision != part.Revision {
			return nil, domain.Problem("INPUT_REVISION_CHANGED", "location", "登记绑定已变化")
		}
		if item.Conversion == nil || item.Conversion.State == dataset.Failed {
			return nil, domain.Problem("CONVERSION_FAILED", "conversion", "请先重试录制转换")
		}
		if item.Conversion.State != dataset.Ready {
			job.Delay = 5 * time.Second
			return nil, nil
		}
		part.Episodes = 1
		job.ready()
		return nil, nil
	case Submit:
		prepared, err := s.runs.Prepare(ctx, batch.Workflow, flowrun.Request{
			DatasetID: part.DatasetID,
			Revision:  batch.Revision,
			Partition: &dataset.DirectoryBinding{Location: loc, Revision: part.Revision},
		})
		if err != nil {
			return nil, err
		}
		return func(tx context.Context) error {
			view, err := s.runs.Submit(tx, prepared, batch.ID)
			if err != nil {
				return err
			}
			part.RunID = view.ID
			part.Phase = Poll
			return nil
		}, nil
	case Poll:
		view, err := s.runs.Progress(ctx, batch.Workflow, part.RunID)
		if err != nil {
			return nil, err
		}
		switch view.Status {
		case "PENDING", "RUNNING":
			job.Delay = 5 * time.Second
		case "COMPLETED":
			if view.ResultID == "" || view.ResultDeleted {
				return nil, domain.Problem("NOT_FOUND", "result", "分区结果不存在")
			}
			part.ResultID = view.ResultID
			part.Phase = Done
			if batch.Target != "" {
				part.Phase = Export
			}
		default:
			return nil, domain.Problem("WORKFLOW_FAILED", "run", "请查看原工作流回执")
		}
	case Export:
		target := storage.Location{ConnectionID: batch.Target, Bucket: batch.TargetBucket, Prefix: batch.TargetPrefix}
		if _, err := s.datasets.ExportPinned(ctx, part.ResultID, target); err != nil {
			return nil, err
		}
		part.Phase = Done
	default:
		return nil, domain.Problem("CONFLICT", "phase", "分区阶段异常")
	}
	return nil, nil
}
