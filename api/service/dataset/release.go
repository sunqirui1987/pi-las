// 本文件负责已有交付记录的查询、冻结和下载。
package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// ReleaseRepository 读取和推进已受理的交付记录。
type ReleaseRepository interface {
	// Release 按范围和数据集查询现有交付；没有任务时返回空。
	Release(context.Context, string, string) (*entity.Release, error)
	// ClaimRelease 领取排队或租约已过期的交付任务，并为本次领取分配新的租约。
	ClaimRelease(context.Context) (*entity.Release, error)
	// SaveRelease 只在持有有效租约时保存阶段或验证结果，不能改写已冻结记录。
	SaveRelease(context.Context, entity.Release) error
	// DecideRelease 原子保存当前批次决定并重新排队，不沿用原验证修订。
	DecideRelease(context.Context, entity.Release, string) error
	// FreezeRelease 条件更新当前已验证批次，拒绝与用户确认摘要不一致的提交。
	FreezeRelease(context.Context, string, string, string) error
}

// ObjectWriter 只允许新增，返回后续复核所需的修订。
type ObjectWriter interface {
	// Put 在获准前缀新增对象，不覆盖已有键，返回可用于回读校验的修订。
	Put(context.Context, string, kodo.Location, string, []byte) (kodo.Object, error)
}

// ReleaseService 处理已受理的共享交付，不再接受新提交。
type ReleaseService struct {
	datasets *DatasetService
	jobs     ReleaseRepository
	writer   ObjectWriter
}

// NewReleaseService 只绑定依赖，后台由网关显式启动。
func NewReleaseService(datasets *DatasetService, jobs ReleaseRepository, writer ObjectWriter) *ReleaseService {
	return &ReleaseService{datasets: datasets, jobs: jobs, writer: writer}
}

// ReleaseView 只公开阶段、特征和已验证摘要。
type ReleaseView struct {
	Plan      json.RawMessage `json:"plan,omitempty"`
	Revision  string          `json:"revision,omitempty"`
	Candidate json.RawMessage `json:"candidate,omitempty"`
	Decisions json.RawMessage `json:"decisions,omitempty"`
	Status    string          `json:"status"`
	Stage     string          `json:"stage"`
	Report    json.RawMessage `json:"report,omitempty"`
	Digest    string          `json:"sha256,omitempty"`
	FrozenAt  *time.Time      `json:"frozen_at,omitempty"`
}

// Status 按工作空间读状态，普通登记返回 NONE。
func (s *ReleaseService) Status(ctx context.Context, id string) (ReleaseView, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return ReleaseView{}, err
	}
	item, err := s.datasets.Detail(ctx, id)
	if err != nil {
		return ReleaseView{}, err
	}
	row, err := s.jobs.Release(ctx, identity.ProjectID, id)
	if err != nil || row == nil {
		return ReleaseView{Status: "NONE"}, err
	}
	if _, err := workflow.ReadDeliveryPlan(row.Plan); err != nil {
		return ReleaseView{}, err
	}
	// 派生帧只在待办期间返回，并重新检查交互读取授权。
	if row.Status == "REVIEW" {
		if err := s.datasets.storage.AuthorizeRead(ctx, identity.ProjectID, item.Location); err != nil {
			return ReleaseView{}, err
		}
	} else {
		row.Candidate = nil
	}
	return ReleaseView{
		Status:    row.Status,
		Plan:      row.Plan,
		Revision:  row.Revision,
		Candidate: row.Candidate,
		Decisions: row.Decisions,
		Stage:     row.Stage,
		Report:    row.Report,
		Digest:    row.Digest,
		FrozenAt:  row.FrozenAt,
	}, nil
}

// Freeze 仅确认当前已验证的完整批次，不再读取可变的原件。
func (s *ReleaseService) Freeze(ctx context.Context, id, digest string) error {
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return err
	}
	return s.jobs.FreezeRelease(ctx, identity.ProjectID, id, digest)
}

// outputLocation 隔离原件和产物，避免派生包被当作源文件。
func outputLocation(loc kodo.Location) kodo.Location {
	loc.Prefix = strings.TrimSuffix(loc.Prefix, "source/") + "delivery/"
	return loc
}

// Download 先核对冻结状态、对象修订和摘要，再允许响应正文。
func (s *ReleaseService) Download(ctx context.Context, id string) ([]byte, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	item, err := s.datasets.Detail(ctx, id)
	if err != nil {
		return nil, err
	}
	row, err := s.jobs.Release(ctx, identity.ProjectID, id)
	if err != nil {
		return nil, err
	}
	if row == nil || row.Status != "FROZEN" {
		return nil, domain.Problem("CONFLICT", "release", "仅可下载已冻结的版本")
	}
	var obj kodo.Object
	if err := json.Unmarshal(row.Artifact, &obj); err != nil {
		return nil, err
	}
	body, err := s.datasets.storage.ReadSmall(ctx, identity.ProjectID, outputLocation(item.Location), obj, maxPackageBytes)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(body)) != row.Digest {
		return nil, invalidDataset("冻结包摘要不一致")
	}
	return body, nil
}
