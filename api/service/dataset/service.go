// Package dataset 管理数据集引用、只读预览和固定输入清单，不处理算子调用。
package dataset

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// Registration 是视频型 LeRobot v3 目录的登记请求。
type Registration struct {
	Name        string         `json:"name"`
	DisplayName string         `json:"display_name,omitempty"`
	Format      Format         `json:"format"`
	Location    *kodo.Location `json:"location"`
}

// Dataset 暴露登记元数据，不包含 Kodo 授权原点或凭证。
type Dataset struct {
	Source              Source        `json:"source"`
	Episodes            *int          `json:"episodes,omitempty"`
	ID                  string        `json:"dataset_id"`
	Name                string        `json:"name"`
	DisplayName         string        `json:"display_name,omitempty"`
	Format              Format        `json:"format"`
	Location            kodo.Location `json:"location,omitzero"`
	PublishedResult     bool          `json:"published_result,omitempty"`
	PublishedSnapshotID string        `json:"-"`
}

// Repository 以工作台范围持久化目录引用和不可变成员清单。
type Repository interface {
	// InsertDataset 在给定范围登记数据集引用，不创建或复制云对象。
	InsertDataset(context.Context, string, Dataset) error
	// UpdateDatasetMetadata 按范围和标识更新名称，不触碰目录绑定。
	UpdateDatasetMetadata(context.Context, string, string, Metadata) error
	// UpdateRecording 锁定新目录授权，按原位置原子更新名称、目录和 Episode 数。
	UpdateRecording(context.Context, string, string, RecordingEdit) error
	// DeleteDataset 删除指定登记，由范围外键保护并发新建的引用。
	DeleteDataset(context.Context, string, string) error
	// BindDataset 仅填充尚未绑定的登记；并发绑定至多一项提交成功。
	BindDataset(context.Context, string, string, Format, kodo.Location, int) error
	// Dataset 按范围和标识读取登记，找不到时返回资源错误。
	Dataset(context.Context, string, string) (Dataset, error)
	// Datasets 按范围查询登记列表，可按名称和格式筛选。
	Datasets(context.Context, string, string, Format) ([]Dataset, error)
	// InsertSnapshot 保存不可变的来源和成员清单，失败时不产生可读快照。
	InsertSnapshot(context.Context, string, Snapshot) error
	// Snapshot 在给定范围内按标识读取快照及固定成员。
	Snapshot(context.Context, string, string) (Snapshot, error)
}

// Storage 读数据不跨入数据库事务；每一次请求都重新核对目录授权。
type Storage interface {
	// recordingEvidenceReader 按登记或快照的对象修订核对并读取录制正文。
	recordingEvidenceReader
	// ReadLocations 返回该范围当前可选的源目录和连接标识，不包含密钥。
	ReadLocations(context.Context, string) ([]kodo.Location, error)
	// ListDirectories 分页浏览授权位置的直接子目录，游标只延续原目录的列举。
	ListDirectories(context.Context, string, kodo.Location, string) (kodo.DirectoryPage, error)
	// AuthorizeRead 检查当前位置的读授权，不下载对象正文。
	AuthorizeRead(context.Context, string, kodo.Location) error
	// List 读取授权目录的一页对象修订和下一页游标，拒绝越界条目。
	List(context.Context, string, kodo.Location, string) ([]kodo.Object, string, error)
}

// DatasetService 装配目录访问与持久化，不拥有底层连接。
type DatasetService struct {
	repository Repository
	storage    Storage
	videoSlots chan struct{}
}

// NewDatasetService 注入工作台仓储和读适配器；构造时不访问外部存储。
func NewDatasetService(repository Repository, storage Storage) *DatasetService {
	return &DatasetService{
		repository: repository,
		storage:    storage,
		videoSlots: make(chan struct{}, parallelPreviewVideos),
	}
}

// ValidateRegistration 核对登记权限与本地连接授权，适合执行于回执事务外。
func (s *DatasetService) ValidateRegistration(ctx context.Context, input Registration) error {
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return err
	}
	if input.Location == nil {
		return domain.Problem("INVALID_INPUT", "location", "请选择 LeRobot v3 数据集根目录")
	}
	if !input.Location.Valid() || strings.Contains(input.Location.Prefix, "://") {
		return domain.Problem("INVALID_INPUT", "location", "目录必须为非空规范路径，并以斜线结尾")
	}
	if err := requireFormat(input.Format); err != nil {
		return err
	}
	// 已发布结果能通过数据集读取，但不能用结果区位置重新登记为可变源。
	roots, err := s.storage.ReadLocations(ctx, identity.WorkspaceID)
	if err != nil {
		return err
	}
	for _, root := range roots {
		if root.ConnectionID == input.Location.ConnectionID && root.Bucket == input.Location.Bucket && strings.HasPrefix(input.Location.Prefix, root.Prefix) {
			return s.storage.AuthorizeRead(ctx, identity.WorkspaceID, *input.Location)
		}
	}
	return kodo.NoReadRoute()
}

// List 返回当前工作台数据集，查询和格式只用于筛选。
func (s *DatasetService) List(ctx context.Context, query string, format Format) ([]Dataset, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	if format != "" {
		if err := requireFormat(format); err != nil {
			return nil, err
		}
	}
	return s.repository.Datasets(ctx, identity.WorkspaceID, query, format)
}

// Detail 读取当前工作台的数据集登记元数据，不访问 Kodo。
func (s *DatasetService) Detail(ctx context.Context, id string) (Dataset, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return Dataset{}, err
	}
	return s.repository.Dataset(ctx, identity.WorkspaceID, id)
}

// Locations 列出当前工作台可用于预览的授权根目录。
func (s *DatasetService) Locations(ctx context.Context) ([]kodo.Location, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	return s.storage.ReadLocations(ctx, identity.WorkspaceID)
}

// Directories 只允许在当前授权的源目录范围内按层浏览。
func (s *DatasetService) Directories(ctx context.Context, location kodo.Location, marker string) (kodo.DirectoryPage, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return kodo.DirectoryPage{}, err
	}
	if !location.Valid() {
		return kodo.DirectoryPage{}, kodo.NoReadRoute()
	}
	return s.storage.ListDirectories(ctx, identity.WorkspaceID, location, marker)
}

// Preview 查看候选目录的有限样本，不会创建数据集或快照。
func (s *DatasetService) Preview(ctx context.Context, location kodo.Location, format Format) (Preview, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return Preview{}, err
	}
	if err := requireFormat(format); err != nil {
		return Preview{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	members, err := s.recordingMembers(read, identity.WorkspaceID, location)
	if err != nil {
		return Preview{}, err
	}
	return previewMembers(members, 1), nil
}

// PreviewDataset 返回指定的 Episode 页，读取授权在每个请求内重新检查。
func (s *DatasetService) PreviewDataset(ctx context.Context, id string, page int) (Preview, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return Preview{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, id)
	if err != nil {
		return Preview{}, err
	}
	if err := item.RequireReadable(); err != nil {
		return Preview{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	members, err := s.registeredMembers(read, identity.WorkspaceID, item)
	if err != nil {
		return Preview{}, err
	}
	return previewMembers(members, page), nil
}

// registeredMembers 普通录制按当前目录解析，结果只读取获准的固定快照。
func (s *DatasetService) registeredMembers(ctx context.Context, workspaceID string, item Dataset) ([]Sample, error) {
	if item.PublishedSnapshotID == "" {
		return s.recordingMembers(ctx, workspaceID, item.Location)
	}
	snapshot, err := s.readPublishedSnapshot(ctx, workspaceID, item)
	if err != nil {
		return nil, err
	}
	return snapshot.Members, nil
}
