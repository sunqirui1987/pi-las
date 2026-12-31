// 本文件集中处理目录浏览、授权和录制预检，不写入数据集登记。
package dataset

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// DirectoryCheck 返回录制概况和本次校验的目录修订。
type DirectoryCheck = formats.Report

// PreparedDirectory 是已在事务外复核、可用于提交的目录引用。
type PreparedDirectory struct {
	device     string
	recordedAt *time.Time
	durationNS *int64
	format     string
	location   storage.Location
	episodes   int
}

// directoryRevision 只接受服务端生成的十六进制目录摘要。
var directoryRevision = regexp.MustCompile("^[0-9a-f]{64}$")

// Locations 列出当前工作台可用于预览的授权根目录。
func (s *DatasetService) Locations(ctx context.Context) ([]storage.Location, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	return s.storage.ReadLocations(ctx, identity.WorkspaceID)
}

// Directories 只允许在当前授权的源目录范围内按层浏览。
func (s *DatasetService) Directories(ctx context.Context, location storage.Location, marker string) (storage.DirectoryPage, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return storage.DirectoryPage{}, err
	}
	if !location.Valid() {
		return storage.DirectoryPage{}, storage.NoReadRoute()
	}
	return s.storage.ListDirectories(ctx, identity.WorkspaceID, location, marker)
}

// CheckDirectory 校验完整录制索引及分片，不创建登记或快照。
func (s *DatasetService) CheckDirectory(ctx context.Context, location storage.Location) (DirectoryCheck, error) {
	if err := s.authorizeDirectory(ctx, location); err != nil {
		return DirectoryCheck{}, err
	}
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return DirectoryCheck{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	objects, err := directory.List(read, s.storage, identity.WorkspaceID, location)
	if err != nil {
		return DirectoryCheck{}, err
	}
	return directory.Check(read, s.storage, identity.WorkspaceID, location, objects)
}

// prepareDirectory 复查存储内容，拒绝使用过期的预检修订。
func (s *DatasetService) prepareDirectory(ctx context.Context, location storage.Location, revision, expectedFormat string) (PreparedDirectory, error) {
	check, err := s.CheckDirectory(ctx, location)
	if err != nil {
		return PreparedDirectory{}, err
	}
	if expectedFormat != "" && expectedFormat != check.Format {
		return PreparedDirectory{}, domain.Problem("INVALID_INPUT", "expected_format", "所选数据格式与目录内容不一致，请重新选择")
	}
	if check.Revision != revision {
		return PreparedDirectory{}, domain.Problem("INPUT_REVISION_CHANGED", "location", "目录在校验后发生变化，请重新校验")
	}
	return preparedDirectory(location, check), nil
}

// AuthorizeBatch 只检查成员和父目录授权，不访问云端对象。
func (s *DatasetService) AuthorizeBatch(ctx context.Context, location storage.Location) error {
	return s.authorizeDirectory(ctx, location)
}

// PreparePartition 在后台直接固定当前子目录修订，避免重复发起预检。
func (s *DatasetService) PreparePartition(ctx context.Context, name string, location storage.Location) (PreparedImport, DirectoryCheck, error) {
	if !validDatasetName(name) {
		return PreparedImport{}, DirectoryCheck{}, domain.Problem("INVALID_INPUT", "name", "分区名称无效")
	}
	report, err := s.CheckDirectory(ctx, location)
	if err != nil {
		return PreparedImport{}, DirectoryCheck{}, err
	}
	directory := preparedDirectory(location, report)
	return PreparedImport{name: name, directory: &directory}, report, nil
}

// preparedDirectory 将服务端校验报告固化为录制引用。
func preparedDirectory(location storage.Location, check DirectoryCheck) PreparedDirectory {
	if check.Format != leRobotFormat {
		location.Artifact = check.Revision
	}
	return PreparedDirectory{
		location:   location,
		episodes:   check.Episodes,
		device:     check.Device,
		recordedAt: check.RecordedAt,
		durationNS: check.DurationNS,
		format:     check.Format,
	}
}

// validateDirectorySelection 校验显式选中的目录和预检修订。
func (s *DatasetService) validateDirectorySelection(ctx context.Context, location storage.Location, revision string) error {
	if !directoryRevision.MatchString(revision) {
		return domain.Problem("INVALID_INPUT", "input_revision", "请先校验所选目录")
	}
	return s.authorizeDirectory(ctx, location)
}

// authorizeDirectory 核对登记权限、目录路径与当前连接授权，不下载正文。
func (s *DatasetService) authorizeDirectory(ctx context.Context, location storage.Location) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if location.Artifact != "" || !location.Valid() || strings.Contains(location.Prefix, "://") {
		return domain.Problem("INVALID_INPUT", "location", "目录必须为非空规范路径，并以斜线结尾")
	}
	roots, err := s.storage.ReadLocations(ctx, identity.WorkspaceID)
	if err != nil {
		return err
	}
	for _, root := range roots {
		if root.ConnectionID == location.ConnectionID && root.Bucket == location.Bucket && strings.HasPrefix(location.Prefix, root.Prefix) {
			return s.storage.AuthorizeRead(ctx, identity.WorkspaceID, location)
		}
	}
	return storage.NoReadRoute()
}
