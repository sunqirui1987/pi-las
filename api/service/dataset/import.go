// 本文件负责首次登记；可只保存名称，也可引用已复核的目录。
package dataset

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// DirectoryImport 是控制台引用录制目录的表单。
type DirectoryImport struct {
	ExpectedFormat string            `json:"expected_format,omitempty"`
	Origin         *Provenance       `json:"origin,omitempty"`
	Revision       string            `json:"input_revision,omitempty"`
	Name           string            `json:"name"`
	Location       *storage.Location `json:"location,omitempty"`
}

// Normalized 修整名称，但不修改大小写敏感的对象路径。
func (d DirectoryImport) Normalized() DirectoryImport {
	d.Name = strings.TrimSpace(d.Name)
	return d
}

// PreparedImport 保存待提交的名称和可选的已复核目录。
type PreparedImport struct {
	name      string
	origin    *Provenance
	directory *PreparedDirectory
}

// ValidateImport 在重放回执前校验目录授权。
func (s *DatasetService) ValidateImport(ctx context.Context, input DirectoryImport) error {
	if _, err := auth.RequireMember(ctx); err != nil {
		return err
	}
	if !validDatasetName(input.Name) {
		return domain.Problem("INVALID_INPUT", "name", "请输入不超过 120 个字符的数据集名称")
	}
	if input.Origin != nil {
		if input.Location == nil {
			return domain.Problem("INVALID_INPUT", "origin", "请先选择录制目录")
		}
		if err := input.Origin.validate(); err != nil {
			return err
		}
	}
	if input.Location == nil && input.Revision == "" && input.ExpectedFormat == "" {
		return nil
	}
	if input.Location == nil {
		return domain.Problem("INVALID_INPUT", "location", "请选择录制数据集根目录")
	}
	return s.validateDirectorySelection(ctx, *input.Location, input.Revision)
}

// PrepareImport 在回执事务外复核所选录制；只登记名称时不访问存储。
func (s *DatasetService) PrepareImport(ctx context.Context, input DirectoryImport) (PreparedImport, error) {
	prepared := PreparedImport{name: input.Name, origin: input.Origin}
	if input.Location == nil {
		return prepared, nil
	}
	directory, err := s.prepareDirectory(ctx, *input.Location, input.Revision, input.ExpectedFormat)
	if err != nil {
		return PreparedImport{}, err
	}
	prepared.directory = &directory
	return prepared, nil
}

// CommitImport 只写共享数据集，由调用方和回执原子提交。
func (s *DatasetService) CommitImport(ctx context.Context, prepared PreparedImport) (string, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return "", err
	}
	item := Dataset{ID: domain.ID("ds_"), Name: prepared.name, Source: SourceUnbound}
	if directory := prepared.directory; directory != nil {
		if err := s.authorizeDirectory(ctx, directory.location.Original()); err != nil {
			return "", err
		}
		item.Location = directory.location
		item.Source = SourceKodo
		item.Device = directory.device
		item.RecordedAt = directory.recordedAt
		item.DurationNS = directory.durationNS
		if prepared.origin != nil {
			if prepared.origin.RecordedAt != nil {
				item.RecordedAt = prepared.origin.RecordedAt
			}
			if prepared.origin.Device != "" {
				item.Device = prepared.origin.Device
			}
		}
		item.Format = directory.format
		if directory.episodes > 0 {
			item.Episodes = &directory.episodes
		}
	}
	if err := s.repository.InsertDataset(ctx, identity.WorkspaceID, item); err != nil {
		return "", err
	}
	return item.ID, nil
}
