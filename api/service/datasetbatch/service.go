// Package datasetbatch 按子目录拆分大规模录制，复用已有的工作流权限、云端存储与回执边界。
package datasetbatch

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Request 用父目录和工作流修订固定批次。导出仅对工作流发布后的版本开放。
type Request struct {
	Name     string           `json:"name"`
	Root     storage.Location `json:"root"`
	Workflow string           `json:"workflow_id,omitempty"`
	Revision int              `json:"revision,omitempty"`
	Target   string           `json:"target_id,omitempty"`
}

// Summary 只返回发起人可见的累计进度，字节数按输入对象统计。
type Summary struct {
	ID          string `json:"batch_id"`
	Name        string `json:"name"`
	Scanned     bool   `json:"scanned"`
	ScanFailure string `json:"scan_failure,omitempty"`
	Total       int64  `json:"total"`
	Completed   int64  `json:"completed"`
	Failed      int64  `json:"failed"`
	Bytes       int64  `json:"bytes"`
	Episodes    int64  `json:"episodes"`
}

// Partition 返回一个分区已提交的检查点，不传递云端地址或租约。
type Partition struct {
	Folder    string `json:"folder,omitempty"`
	Position  int64  `json:"position"`
	Phase     string `json:"phase"`
	Failure   string `json:"failure,omitempty"`
	DatasetID string `json:"dataset_id,omitempty"`
	RunID     string `json:"run_id,omitempty"`
	ResultID  string `json:"result_id,omitempty"`
	Revision  string `json:"revision,omitempty"`
	Episodes  int64  `json:"episodes"`
	Bytes     int64  `json:"bytes"`
}

// Page 返回一个批次的有界分区清单。
type Page struct {
	// Summary 与列表共用统计字段。
	Summary
	Items []Partition `json:"items"`
	Next  int64       `json:"next,omitempty"`
}

// Repository 通过同一事务提交业务记录和租约检查点。
type Repository interface {
	// Create 在受理事务内登记扫描任务。
	Create(context.Context, entity.DatasetBatch) error
	// List 返回本人最近的批次。
	List(context.Context, auth.Identity) ([]Summary, error)
	// Page 按位置游标读取本人批次的分区索引。
	Page(context.Context, auth.Identity, string, int64, bool) (Page, error)
	// Claim 只领取到期且未完成的分区。
	Claim(context.Context) (*Job, error)
	// Commit 持有有效租约时才提交登记、运行或轮询进度。
	Commit(context.Context, *Job, CommitWork) error
	// Retry 只允许发起人恢复可重入的失败分区。
	Retry(context.Context, auth.Identity, string, int64) (entity.DatasetPartition, error)
}

// CommitWork 只允许数据库操作，失败回滚整个检查点。
type CommitWork func(context.Context) error

// Service 通过显式装配连接数据集与工作流，构造时不启动轮询。
type Service struct {
	repo     Repository
	datasets *dataset.DatasetService
	flows    *workflow.Service
	runs     *flowrun.Service
	accounts dataset.ConversionAccounts
}

// NewService 使用同一网关和共享事务连接执行分区。
func NewService(repo Repository, datasets *dataset.DatasetService, flows *workflow.Service, runs *flowrun.Service, accounts dataset.ConversionAccounts) *Service {
	return &Service{
		repo:     repo,
		datasets: datasets,
		flows:    flows,
		runs:     runs,
		accounts: accounts,
	}
}

// ValidatePlan 在回执事务外编译工作流，避免为错误的批量计划登记大量录制。
func (s *Service) ValidatePlan(ctx context.Context, input Request) error {
	name := strings.TrimSpace(input.Name)
	invalidPlan := (input.Workflow == "") != (input.Revision == 0) || input.Revision < 0 || len(input.Workflow) > 128 || len(input.Target) > 128
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.ContainsFunc(name, unicode.IsControl) || invalidPlan || input.Target != "" && input.Workflow == "" {
		return domain.Problem("INVALID_INPUT", "batch", "请填写批次名称和有效的工作流修订")
	}
	if input.Workflow != "" {
		return s.flows.ValidateBatch(ctx, input.Workflow, input.Revision)
	}
	return nil
}

// Create 在回执事务中验证目录范围，首次列举和对象读取延迟至事务提交后。
func (s *Service) Create(ctx context.Context, input Request) (Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Summary{}, err
	}
	if err := s.datasets.AuthorizeBatch(ctx, input.Root); err != nil {
		return Summary{}, err
	}
	name := strings.TrimSpace(input.Name)
	batch := entity.DatasetBatch{
		WorkspaceID:  actor.WorkspaceID,
		Subject:      actor.Subject,
		ID:           domain.ID("batch_"),
		Name:         name,
		ConnectionID: input.Root.ConnectionID,
		Bucket:       input.Root.Bucket,
		Prefix:       input.Root.Prefix,
		Workflow:     input.Workflow,
		Revision:     input.Revision,
		Target:       input.Target,
	}
	if input.Target != "" {
		targets, err := s.datasets.Targets(ctx)
		if err != nil {
			return Summary{}, err
		}
		for _, target := range targets {
			if target.ConnectionID == input.Target {
				if target.Bucket == input.Root.Bucket && (strings.HasPrefix(target.Prefix, input.Root.Prefix) || strings.HasPrefix(input.Root.Prefix, target.Prefix)) {
					return Summary{}, domain.Problem("INVALID_INPUT", "target_id", "结果目录不能和批次来源重叠")
				}
				batch.TargetBucket = target.Bucket
				batch.TargetPrefix = target.Prefix
			}
		}
		if batch.TargetBucket == "" {
			return Summary{}, storage.NoReadRoute()
		}
	}
	if err := s.repo.Create(ctx, batch); err != nil {
		return Summary{}, err
	}
	return Summary{ID: batch.ID, Name: name}, nil
}

// List 只列出当前发起人的批次。
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx, actor)
}

// Page 读取已持久化的分区位置，不联系外部存储。
func (s *Service) Page(ctx context.Context, id string, after int64, failedOnly bool) (Page, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Page{}, err
	}
	return s.repo.Page(ctx, actor, id, after, failedOnly)
}

// Retry 恢复失败检查点，不重新提交已有编号的工作流。
func (s *Service) Retry(ctx context.Context, id string, position int64) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	part, err := s.repo.Retry(ctx, actor, id, position)
	if err != nil || part.Phase != Convert || part.Failure != "CONVERSION_FAILED" {
		return err
	}
	// 分区与转换任务在同一回执事务内恢复，其他登记可能已经重试过这条共享录制。
	item, err := s.datasets.Detail(ctx, part.DatasetID)
	if err != nil {
		return err
	}
	if item.Conversion == nil || item.Conversion.Revision != part.Revision {
		return domain.Problem("INPUT_REVISION_CHANGED", "revision", "数据集已换绑")
	}
	if item.Conversion.State == dataset.Failed {
		return s.datasets.RetryConversion(ctx, part.DatasetID, part.Revision)
	}
	return nil
}
