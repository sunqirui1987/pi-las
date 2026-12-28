// 本文件集中处理目录浏览、授权和录制预检，不写入数据集登记。
package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// DirectoryCheck 返回录制概况和本次校验的目录修订。
type DirectoryCheck struct {
	Episodes int    `json:"episodes"`
	Cameras  int    `json:"cameras"`
	Revision string `json:"input_revision"`
}

// PreparedDirectory 是已在事务外复核、可用于提交的目录引用。
type PreparedDirectory struct {
	location storage.Location
	episodes int
}

// directoryRevision 只接受服务端生成的十六进制目录摘要。
var directoryRevision = regexp.MustCompile("^[0-9a-f]{64}$")

// Locations 列出当前工作台可用于预览的授权根目录。
func (s *DatasetService) Locations(ctx context.Context) ([]storage.Location, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	return s.storage.ReadLocations(ctx, identity.WorkspaceID)
}

// Directories 只允许在当前授权的源目录范围内按层浏览。
func (s *DatasetService) Directories(ctx context.Context, location storage.Location, marker string) (storage.DirectoryPage, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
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
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return DirectoryCheck{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	objects, err := s.listObjects(read, identity.WorkspaceID, location)
	if err != nil {
		return DirectoryCheck{}, err
	}
	return s.checkRecordingDirectory(read, identity.WorkspaceID, location, objects)
}

// prepareDirectory 复查存储内容，拒绝使用过期的预检修订。
func (s *DatasetService) prepareDirectory(ctx context.Context, location storage.Location, revision string) (PreparedDirectory, error) {
	check, err := s.CheckDirectory(ctx, location)
	if err != nil {
		return PreparedDirectory{}, err
	}
	if check.Revision != revision {
		return PreparedDirectory{}, domain.Problem("INPUT_REVISION_CHANGED", "location", "目录在校验后发生变化，请重新校验")
	}
	return PreparedDirectory{location: location, episodes: check.Episodes}, nil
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
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return err
	}
	if !location.Valid() || strings.Contains(location.Prefix, "://") {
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

// checkRecordingDirectory 校验录制结构与对象修订，防止预检后登记不同的录制。
func (s *DatasetService) checkRecordingDirectory(ctx context.Context, workspaceID string, location storage.Location, objects []storage.Object) (DirectoryCheck, error) {
	for _, object := range objects {
		path, ok := strings.CutPrefix(object.Key, location.Prefix)
		if !ok || !validRecordingPath(path) {
			return DirectoryCheck{}, domain.Problem("INVALID_INPUT", "location", "录制目录包含无效的对象路径")
		}
		if strings.HasSuffix(path, "/meta/info.json") {
			return DirectoryCheck{}, domain.Problem("INVALID_INPUT", "location", "所选目录包含嵌套录制，请选择单份录制的根目录")
		}
	}
	records, err := lerobot.Scan(ctx, s.storage, workspaceID, location, objects)
	if err != nil {
		return DirectoryCheck{}, err
	}
	if len(records) == 0 {
		return DirectoryCheck{}, domain.Problem("NO_READABLE_SAMPLE", "location", "目录中没有可用的 Episode")
	}
	check := DirectoryCheck{Episodes: len(records), Cameras: len(records[0].Episode.Cameras)}
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	if err := encoder.Encode(location); err != nil {
		return DirectoryCheck{}, err
	}
	// 列举结果已按键排序；每个对象都复查修订，包括非 Episode 对象。
	for _, object := range objects {
		if err := s.storage.Verify(ctx, workspaceID, location, object); err != nil {
			return DirectoryCheck{}, err
		}
		if err := encoder.Encode(object); err != nil {
			return DirectoryCheck{}, err
		}
	}
	check.Revision = fmt.Sprintf("%x", digest.Sum(nil))
	return check, nil
}

// validRecordingPath 拒绝无效的录制相对路径。
func validRecordingPath(path string) bool {
	return path != "." && len(path) <= 768 && fs.ValidPath(path) && !strings.ContainsRune(path, '\\')
}
