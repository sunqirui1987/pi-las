// 本文件验证控制台导入并记录首次校验时的来源和 Episode 数量。
package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// Source 区分控制台导入方式，历史未知来源为空。
type Source string

const (
	// SourceKodo 表示登记后仍从原目录读取。
	SourceKodo Source = "KODO"
	// SourceTarget 表示尚未发布、不可作为输入的结果目标。
	SourceTarget Source = "TARGET"
	// SourceUnbound 表示仅登记名称和格式，尚未绑定录制目录。
	SourceUnbound Source = "UNBOUND"
)

// DirectoryImport 是控制台引用录制目录的表单。
type DirectoryImport struct {
	Format   Format         `json:"format"`
	Revision string         `json:"input_revision,omitempty"`
	Name     string         `json:"name"`
	Location *kodo.Location `json:"location,omitempty"`
}

// Normalized 修整名称，但不修改大小写敏感的对象路径。
func (d DirectoryImport) Normalized() DirectoryImport {
	d.Name = strings.TrimSpace(d.Name)
	return d
}

// registration 生成当前支持的目录类型。
func (d DirectoryImport) registration() Registration {
	return Registration{Name: d.Name, Format: d.Format, Location: d.Location}
}

// PreparedImport 保存已校验但尚未登记的目录引用。
type PreparedImport struct {
	registration Registration
	episodes     int
}

// validImportName 在登记源目录和预留结果目标时使用相同名称约束。
func validImportName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 120 && !strings.ContainsFunc(name, unicode.IsControl)
}

// ValidateDirectoryImport 在重放回执前校验目录授权。
func (s *DatasetService) ValidateDirectoryImport(ctx context.Context, input DirectoryImport) error {
	if _, err := consoleDatasetIdentity(ctx); err != nil {
		return err
	}
	if !validImportName(input.Name) {
		return domain.Problem("INVALID_INPUT", "name", "请输入不超过 120 个字符的数据集名称")
	}
	if input.Location == nil && input.Revision == "" {
		return requireFormat(input.Format)
	}
	return s.validateDirectorySelection(ctx, input.registration(), input.Revision)
}

// validateDirectorySelection 校验显式选中的目录和预检修订。
func (s *DatasetService) validateDirectorySelection(ctx context.Context, input Registration, revision string) error {
	if !directoryRevision.MatchString(revision) {
		return domain.Problem("INVALID_INPUT", "input_revision", "请先校验所选目录")
	}
	return s.ValidateRegistration(ctx, input)
}

// directoryRevision 只接受服务端生成的十六进制目录摘要。
var directoryRevision = regexp.MustCompile("^[0-9a-f]{64}$")

// DirectoryCheck 返回录制概况、整包容量提示和本次校验的目录修订。
type DirectoryCheck struct {
	Format          Format `json:"format"`
	Episodes        int    `json:"episodes"`
	Cameras         int    `json:"cameras"`
	ExceedsRunLimit bool   `json:"exceeds_run_limit"`
	Revision        string `json:"input_revision"`
}

// CheckDirectory 校验完整录制索引及分片，不创建登记或快照。
func (s *DatasetService) CheckDirectory(ctx context.Context, input Registration) (DirectoryCheck, error) {
	if err := s.ValidateRegistration(ctx, input); err != nil {
		return DirectoryCheck{}, err
	}
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return DirectoryCheck{}, err
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	objects, err := s.listObjects(read, identity.WorkspaceID, *input.Location)
	if err != nil {
		return DirectoryCheck{}, err
	}
	return s.checkImportMembers(read, identity.WorkspaceID, *input.Location, objects)
}

// PrepareDirectory 复核所选目录，拒绝预检后已变化的录制。
func (s *DatasetService) PrepareDirectory(ctx context.Context, input DirectoryImport) (PreparedImport, error) {
	registration := input.registration()
	if registration.Location == nil {
		return PreparedImport{registration: registration}, nil
	}
	return s.prepareSelection(ctx, registration, input.Revision)
}

// prepareSelection 复查存储内容，可用于新增引用或绑定既有记录。
func (s *DatasetService) prepareSelection(ctx context.Context, registration Registration, revision string) (PreparedImport, error) {
	check, err := s.CheckDirectory(ctx, registration)
	if err != nil {
		return PreparedImport{}, err
	}
	if check.Revision != revision {
		return PreparedImport{}, domain.Problem("INPUT_REVISION_CHANGED", "location", "目录在校验后发生变化，请重新校验")
	}
	return PreparedImport{registration: registration, episodes: check.Episodes}, nil
}

// checkImportMembers 校验录制结构，并固定正式运行会读取的全部对象。
func (s *DatasetService) checkImportMembers(ctx context.Context, workspaceID string, location kodo.Location, objects []kodo.Object) (DirectoryCheck, error) {
	for _, object := range objects {
		path, ok := strings.CutPrefix(object.Key, location.Prefix)
		if !ok || !safeBundlePath(path) {
			return DirectoryCheck{}, domain.Problem("INVALID_INPUT", "location", "录制目录包含无效的对象路径")
		}
		if strings.HasSuffix(path, "/meta/info.json") {
			return DirectoryCheck{}, domain.Problem("INVALID_INPUT", "location", "所选目录包含嵌套录制，请选择单份录制的根目录")
		}
	}
	members, err := scanEpisodes(ctx, s.storage, workspaceID, location, objects)
	if err != nil {
		return DirectoryCheck{}, err
	}
	if len(members) == 0 {
		return DirectoryCheck{}, domain.Problem("NO_READABLE_SAMPLE", "location", "目录中没有可用的 Episode")
	}
	check := DirectoryCheck{Format: LeRobotV3, Episodes: len(members)}
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	if err := encoder.Encode(location); err != nil {
		return DirectoryCheck{}, err
	}
	cameraKeys := make(map[string]bool)
	for _, member := range members {
		for _, camera := range member.Episode.Cameras {
			cameraKeys[camera.Key] = true
		}
	}
	check.Cameras = len(cameraKeys)
	remaining := MaxBundleBytes
	// 列举结果已按键排序；每个对象都复查修订，包括非 Episode 对象。
	for _, object := range objects {
		if err := s.storage.Verify(ctx, workspaceID, location, object); err != nil {
			return DirectoryCheck{}, err
		}
		if object.Size > remaining {
			check.ExceedsRunLimit = true
		} else {
			remaining -= object.Size
		}
		if err := encoder.Encode(object); err != nil {
			return DirectoryCheck{}, err
		}
	}
	check.Revision = fmt.Sprintf("%x", digest.Sum(nil))
	return check, nil
}

// CommitImport 只写共享数据集，由调用方和回执原子提交。
func (s *DatasetService) CommitImport(ctx context.Context, prepared PreparedImport) (string, error) {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return "", err
	}
	input := prepared.registration
	item := Dataset{ID: domain.ID("ds_"), Name: input.Name, Format: input.Format, Source: SourceUnbound}
	if input.Location != nil {
		if err := s.ValidateRegistration(ctx, input); err != nil {
			return "", err
		}
		item.Location = *input.Location
		item.Source = SourceKodo
		item.Episodes = &prepared.episodes
	}
	if err := s.repository.InsertDataset(ctx, identity.WorkspaceID, item); err != nil {
		return "", err
	}
	return item.ID, nil
}
