// 本文件管理原始容器的异步转换。运行、预览和导出只使用已发布的 LeRobot 文件。
package dataset

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const (
	// Queued 表示等待网关领取。
	Queued = "QUEUED"
	// Running 表示已持有有效的转换租约。
	Running = "RUNNING"
	// Ready 表示完整文件与校验结果已原子发布。
	Ready = "READY"
	// Failed 表示转换失败，需要显式重试或重新登记。
	Failed            = "FAILED"
	conversionTimeout = 5 * time.Minute
)

// Conversion 是工作台成员可见的转换状态，不含云端地址和租约。
type Conversion struct {
	Format   string `json:"input_format"`
	State    string `json:"state"`
	Attempts int    `json:"attempts"`
	Failure  string `json:"failure,omitempty"`
	Revision string `json:"revision"`
}

// ConversionJob 固定本轮领取的输入、工作台和结算令牌。
type ConversionJob struct {
	Subject   string
	Workspace string
	Location  storage.Location
	Format    string
	Revision  string
	Lease     string
	Attempt   int
}

// ConversionRepository 在事务内切换任务状态，文件正文按需独立读取。
type ConversionRepository interface {
	// ClaimConversion 领取待处理或租约过期的任务，无待办时返回空指针。
	ClaimConversion(context.Context, string, time.Time, time.Time) (*ConversionJob, error)
	// FinishConversion 在同一事务中核对租约，发布完整产物或记录安全失败原因。
	FinishConversion(context.Context, ConversionJob, map[string]entity.CloudFile, string) error
	// RetryConversion 只允许仍绑定该修订的失败任务回到队列。
	RetryConversion(context.Context, string, string, string) error
	// ConversionFiles 只返回已完成转换的文件清单。
	ConversionFiles(context.Context, string, storage.Location) ([]storage.Object, error)
	// ConversionFile 按工作台、录制修订、路径和摘要读取云端引用。
	ConversionFile(context.Context, string, storage.Location, storage.Object) (entity.CloudFile, error)
}

// RetryConversion 在原登记未换绑、录制仍授权时才允许发起重试。
func (s *DatasetService) RetryConversion(ctx context.Context, id, revision string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if !directoryRevision.MatchString(revision) {
		return domain.Problem("INVALID_INPUT", "revision", "请提供失败任务的修订")
	}
	return s.repository.RetryConversion(ctx, actor.WorkspaceID, id, revision)
}

// ConversionAccounts 为后台转换复核保存的操作人，禁用账号不能继续访问源目录。
type ConversionAccounts interface {
	// ResolveWorkspace 读取当前启用状态与工作台授权。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// ConversionWorker 由网关显式管理生命周期。
type ConversionWorker struct {
	datasets *DatasetService
	accounts ConversionAccounts
}

// NewConversionWorker 只装配依赖，不提前启动领取循环。
func NewConversionWorker(datasets *DatasetService, accounts ConversionAccounts) *ConversionWorker {
	return &ConversionWorker{datasets: datasets, accounts: accounts}
}

// Serve 在每个网关中串行转换，退出时取消读取，由下次领取恢复未提交任务。
func (s *ConversionWorker) Serve(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		processed, err := s.ConvertNext(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logging.FromContext(ctx).LogAttrs(ctx, slog.LevelError, "dataset.conversion_worker_error", logging.ErrorAttrs(err)...)
		}
		if processed && err == nil {
			timer.Reset(0)
		} else {
			timer.Reset(time.Second)
		}
	}
}

// ConvertNext 处理一条录制。纯本地转换允许在进程退出后重做，只有当前领取者可以发布。
func (s *ConversionWorker) ConvertNext(ctx context.Context) (bool, error) {
	now := time.Now().UTC()
	job, err := s.datasets.repository.ClaimConversion(ctx, domain.WorkspaceID, now, now.Add(conversionTimeout+time.Minute))
	if err != nil || job == nil {
		return false, err
	}
	logger := logging.FromContext(ctx).With(
		"workspace_id", job.Workspace,
		"conversion_id", job.Revision,
		"attempt", job.Attempt,
		"format", job.Format,
	)
	logger.InfoContext(ctx, "dataset.conversion_started")
	read, cancel := context.WithTimeout(ctx, conversionTimeout)
	defer cancel()
	actor, convertErr := s.accounts.ResolveWorkspace(read, job.Subject, job.Workspace)
	var files map[string]entity.CloudFile
	if convertErr == nil {
		ctx = auth.WithIdentity(ctx, actor)
		files, convertErr = s.datasets.convert(auth.WithIdentity(read, actor), *job)
		if convertErr == nil {
			_, convertErr = s.accounts.ResolveWorkspace(read, job.Subject, job.Workspace)
		}
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	failure := ""
	if convertErr != nil {
		files = nil
		failure = "读取或转换失败，请检查录制和存储授权后重试"
		var problem *domain.Error
		if errors.As(convertErr, &problem) {
			failure = problem.Message
		}
	}
	if err := s.datasets.repository.FinishConversion(ctx, *job, files, failure); err != nil {
		logger.LogAttrs(ctx, slog.LevelError, "dataset.conversion_commit_failed", logging.ErrorAttrs(err)...)
		return true, err
	}
	if convertErr != nil {
		logger.LogAttrs(ctx, slog.LevelWarn, "dataset.conversion_failed", logging.ErrorAttrs(convertErr)...)
	} else {
		logger.InfoContext(ctx, "dataset.conversion_ready", "files", len(files))
	}
	return true, nil
}

// convert 在数据库事务外读取一次正文，并在转换前后检查授权与目录清单。
func (s *DatasetService) convert(ctx context.Context, job ConversionJob) (map[string]entity.CloudFile, error) {
	objects, err := directory.List(ctx, s.storage, job.Workspace, job.Location)
	if err != nil {
		return nil, err
	}
	report, err := directory.Check(ctx, s.storage, job.Workspace, job.Location, objects)
	if err != nil {
		return nil, err
	}
	if report.Revision != job.Revision || report.Format != job.Format {
		return nil, previewRevisionChanged()
	}
	files, err := formats.Convert(ctx, s.storage, job.Workspace, job.Location, report, objects)
	if err != nil {
		return nil, logging.DiagnoseIfMissing(err, logging.Failure{
			Component: "dataset",
			Operation: "convert_recording",
			Reason:    "conversion_failed",
		})
	}
	if err := validateGenerated(ctx, job, files); err != nil {
		return nil, err
	}
	current, err := directory.List(ctx, s.storage, job.Workspace, job.Location)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(objects, current) {
		return nil, previewRevisionChanged()
	}
	root, err := cloudfile.Target(ctx, s.writer, job.Workspace)
	if err != nil {
		return nil, err
	}
	prefix := "managed/datasets/" + job.Revision + "/"
	if root.Bucket == job.Location.Bucket && (strings.HasPrefix(root.Prefix+prefix, job.Location.Prefix) || strings.HasPrefix(job.Location.Prefix, root.Prefix+prefix)) {
		return nil, domain.Problem("INVALID_INPUT", "location", "托管结果目录不能与原始录制重叠")
	}
	refs := make(map[string]entity.CloudFile, len(files))
	for _, path := range slices.Sorted(maps.Keys(files)) {
		ref, err := cloudfile.Write(ctx, s.writer, job.Workspace, root, prefix+path, files[path])
		if err != nil {
			return nil, err
		}
		refs[path] = ref
	}
	return refs, nil
}
