// 本文件管理首次绑定和换绑：先校验请求，再复核录制，最后提交登记。
package dataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// DirectoryBinding 指定目录、可选的预期格式和预检修订。
type DirectoryBinding struct {
	ExpectedFormat string           `json:"expected_format,omitempty"`
	Location       storage.Location `json:"location"`
	Revision       string           `json:"input_revision"`
}

// ValidateBinding 在回执重放前校验共享身份、登记存在性和现行目录授权。
func (s *DatasetService) ValidateBinding(ctx context.Context, id string, input DirectoryBinding) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if _, err := s.repository.Dataset(ctx, identity.WorkspaceID, id); err != nil {
		return err
	}
	return s.validateDirectorySelection(ctx, input.Location, input.Revision)
}

// PrepareBinding 只为待绑定记录在事务外读取录制并复核修订。
func (s *DatasetService) PrepareBinding(ctx context.Context, id string, input DirectoryBinding) (PreparedDirectory, error) {
	item, err := s.Detail(ctx, id)
	if err != nil {
		return PreparedDirectory{}, err
	}
	if item.Source != SourceUnbound {
		return PreparedDirectory{}, BindingConflict()
	}
	return s.prepareDirectory(ctx, input.Location, input.Revision, input.ExpectedFormat)
}

// CommitBinding 在回执事务内重新授权，并以条件更新裁决并发绑定。
func (s *DatasetService) CommitBinding(ctx context.Context, id string, prepared PreparedDirectory) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	if err := s.authorizeDirectory(ctx, prepared.location.Original()); err != nil {
		return err
	}
	return s.repository.BindDataset(ctx, identity.WorkspaceID, id, prepared.location, prepared.episodes, prepared.format, Provenance{Device: prepared.device, RecordedAt: prepared.recordedAt}, prepared.durationNS)
}

// BindingConflict 表示已有目录或记录的用途不允许绑定。
func BindingConflict() error {
	return domain.Problem("CONFLICT", "dataset_id", "只有待绑定的数据集可以绑定目录，请刷新详情")
}

// Edit 指定名称修改以及可选的、已经预检的目录更换。
type Edit struct {
	// Metadata 是与目录变更一起提交的名称。
	Metadata
	Directory *DirectoryEdit `json:"directory,omitempty"`
}

// DirectoryEdit 使用弹窗打开时的位置作为并发前置条件。
type DirectoryEdit struct {
	Previous storage.Location `json:"previous_location"`
	// DirectoryBinding 是所选新目录及其预检修订。
	DirectoryBinding
}

// RecordingEdit 是仓储原子提交所需的名称、位置与校验结果。
type RecordingEdit struct {
	DurationNS *int64
	Metadata   Metadata
	Previous   storage.Location
	Location   storage.Location
	Format     string
	Episodes   int
}

// ValidateEditDirectory 在重放回执前检查当前的新源授权，不访问云端对象。
func (s *DatasetService) ValidateEditDirectory(ctx context.Context, input Edit) error {
	if _, err := auth.RequireMember(ctx); err != nil {
		return err
	}
	if err := validateMetadata(input.Metadata); err != nil {
		return err
	}
	directory := input.Directory
	if directory == nil || !directory.Previous.Valid() || directory.Previous == directory.Location {
		return domain.Problem("INVALID_INPUT", "directory", "请选择不同的录制目录")
	}
	return s.validateDirectorySelection(ctx, directory.Location, directory.Revision)
}

// PrepareEditDirectory 在事务外重新检查完整录制，不能提交过期预检。
func (s *DatasetService) PrepareEditDirectory(ctx context.Context, id string, input Edit) (RecordingEdit, error) {
	item, err := s.Detail(ctx, id)
	if err != nil {
		return RecordingEdit{}, err
	}
	directory := input.Directory
	if directory == nil || item.Source != SourceKodo || item.IsResult || item.Location != directory.Previous {
		return RecordingEdit{}, DirectoryEditConflict()
	}
	prepared, err := s.prepareDirectory(ctx, directory.Location, directory.Revision, directory.ExpectedFormat)
	if err != nil {
		return RecordingEdit{}, err
	}
	if input.Origin == nil {
		input.Origin = &Provenance{Device: prepared.device, RecordedAt: prepared.recordedAt}
	}
	return RecordingEdit{
		DurationNS: prepared.durationNS,
		Metadata:   input.Metadata,
		Previous:   directory.Previous,
		Location:   prepared.location,
		Episodes:   prepared.episodes,
		Format:     prepared.format,
	}, nil
}

// CommitEditDirectory 由仓储在回执事务内锁定新目录授权，并核对原目录后更新。
func (s *DatasetService) CommitEditDirectory(ctx context.Context, id string, input RecordingEdit) error {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	return s.repository.UpdateRecording(ctx, identity.WorkspaceID, id, input)
}

// DirectoryEditConflict 表示登记不支持换绑，或打开弹窗后的原目录已变化。
func DirectoryEditConflict() error {
	return domain.Problem("CONFLICT", "directory", "只有仍指向原目录的普通录制可以换绑，请刷新列表后重试")
}
