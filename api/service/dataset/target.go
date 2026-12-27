// 本文件预留正式结果区中的数据集位置，不启动运行或创建云端对象。
package dataset

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// ResultRoots 提供控制台可用的写入授权；加锁查询必须与登记共用事务。
type ResultRoots interface {
	// ResultLocations 列出共享范围内当前启用的结果区，不返回写入凭证。
	ResultLocations(context.Context, string) ([]kodo.Location, error)
	// ResultLocation 返回指定结果区的位置；事务中可请求持锁以防授权撤销越过登记提交。
	ResultLocation(context.Context, string, string, bool) (kodo.Location, error)
}

// RunTargetIDPrefix 保留给控制台自动预留的结果目录，不作为显式目标使用。
const RunTargetIDPrefix = "dst_run_"

// IsRunTargetID 判断数据集标识是否属于控制台运行的内部目标。
func IsRunTargetID(id string) bool {
	return strings.HasPrefix(id, RunTargetIDPrefix)
}

// TargetService 将正式结果区授权与待写入登记关联。
type TargetService struct {
	datasets Repository
	roots    ResultRoots
}

// NewTargetService 注入共享事务中的数据集与结果区仓储。
func NewTargetService(datasets Repository, roots ResultRoots) *TargetService {
	return &TargetService{datasets: datasets, roots: roots}
}

// TargetInput 只由用户指定名称、格式及连接；目录由服务端分配。
type TargetInput struct {
	Name         string `json:"name"`
	Format       Format `json:"format"`
	ConnectionID string `json:"connection_id"`
}

// Normalized 修整用户名称而不修改连接标识。
func (input TargetInput) Normalized() TargetInput {
	input.Name = strings.TrimSpace(input.Name)
	return input
}

// consoleDatasetIdentity 只允许共享工作台的登录用户维护控制台数据集。
func consoleDatasetIdentity(ctx context.Context) (auth.Identity, error) {
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return auth.Identity{}, err
	}
	if identity.Kind != auth.ConsoleSession || identity.WorkspaceID != domain.WorkspaceID || identity.Subject == "" {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "此数据集操作只对共享工作台开放")
	}
	return identity, nil
}

// Locations 只投影当前已启用的结果区，不包含凭证与访问地址。
func (s *TargetService) Locations(ctx context.Context) ([]kodo.Location, error) {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return nil, err
	}
	return s.roots.ResultLocations(ctx, identity.WorkspaceID)
}

// Validate 在查找回执前重新校验当前授权，重放也不能绕过停用。
func (s *TargetService) Validate(ctx context.Context, input TargetInput) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	if !validImportName(input.Name) || input.ConnectionID == "" || len(input.ConnectionID) > 128 {
		return domain.Problem("INVALID_INPUT", "target", "请输入有效的数据集名称并选择正式结果区")
	}
	if err := requireFormat(input.Format); err != nil {
		return err
	}
	_, err = s.roots.ResultLocation(ctx, identity.WorkspaceID, input.ConnectionID, false)
	return err
}

// Create 在回执事务里锁定授权并登记独立目录；期间不访问七牛。
func (s *TargetService) Create(ctx context.Context, input TargetInput) (string, error) {
	pin, err := s.create(ctx, input, domain.ID("ds_"))
	return pin.DatasetID, err
}

// ValidateRunRoot 核对控制台所选的结果区，正式受理时还会持锁重新检查。
func (s *TargetService) ValidateRunRoot(ctx context.Context, connectionID string) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	_, err = s.roots.ResultLocation(ctx, identity.WorkspaceID, connectionID, false)
	return err
}

// AllocateRunTarget 只在受理事务内预留目录，结果与运行及幂等回执一起提交。
func (s *TargetService) AllocateRunTarget(ctx context.Context, connectionID, runID string) (TargetPin, error) {
	return s.create(ctx, TargetInput{
		Name: "运行目标 " + runID, Format: LeRobotV3, ConnectionID: connectionID,
	}, RunTargetIDPrefix+runID)
}

// create 持锁固定结果区并登记目标；期间不进行存储 I/O。
func (s *TargetService) create(ctx context.Context, input TargetInput, id string) (TargetPin, error) {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return TargetPin{}, err
	}
	location, err := s.roots.ResultLocation(ctx, identity.WorkspaceID, input.ConnectionID, true)
	if err != nil {
		return TargetPin{}, err
	}
	location.Prefix += id + "/"
	if !location.Valid() {
		return TargetPin{}, domain.Problem("INVALID_INPUT", "location", "正式结果区的目录过长，无法分配数据集目录")
	}
	item := Dataset{ID: id, Name: input.Name, Format: input.Format, Source: SourceTarget, Location: location}
	if err := s.datasets.InsertDataset(ctx, identity.WorkspaceID, item); err != nil {
		return TargetPin{}, err
	}
	return TargetPin{DatasetID: id, Format: input.Format, Location: location}, nil
}

// RequireReadable 拦截未绑定来源或尚无正式产物的记录。
func (d Dataset) RequireReadable() error {
	if d.Source == SourceUnbound {
		return domain.Problem("CONFLICT", "dataset_id", "数据集尚未绑定目录，暂不可读取")
	}
	if d.Source == SourceTarget {
		return domain.Problem("CONFLICT", "dataset_id", "数据集尚未写入，暂不可读取")
	}
	return nil
}
