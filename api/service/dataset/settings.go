// 本文件维护共享登记名称和已绑定录制的目录引用。
package dataset

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// Metadata 指定登记名称和可选显示名称，空显示名称恢复按登记名称展示。
type Metadata struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// Edit 指定名称修改以及可选的、已经预检的目录更换。
type Edit struct {
	Metadata
	Directory *DirectoryEdit `json:"directory,omitempty"`
}

// DirectoryEdit 使用弹窗打开时的位置作为并发前置条件。
type DirectoryEdit struct {
	Previous kodo.Location `json:"previous_location"`
	DirectoryBinding
}

// RecordingEdit 是仓储原子提交所需的名称、位置与校验结果。
type RecordingEdit struct {
	Metadata Metadata
	Previous kodo.Location
	Location kodo.Location
	Episodes int
}

// Normalized 对两个名称去除首尾空白，确保等效提交共用幂等摘要。
func (input Metadata) Normalized() Metadata {
	input.Name = strings.TrimSpace(input.Name)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	return input
}

// UpdateMetadata 仅允许共享工作台成员编辑指定登记的名称。
func (s *DatasetService) UpdateMetadata(ctx context.Context, id string, input Metadata) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	if err := validateMetadata(input); err != nil {
		return err
	}
	return s.repository.UpdateDatasetMetadata(ctx, identity.WorkspaceID, id, input)
}

// validateMetadata 对重命名与目录编辑应用相同的名称约束。
func validateMetadata(input Metadata) error {
	if !validImportName(input.Name) {
		return domain.Problem("INVALID_INPUT", "name", "请输入不超过 120 个字符的数据集名称")
	}
	if input.DisplayName != "" && !validImportName(input.DisplayName) {
		return domain.Problem("INVALID_INPUT", "display_name", "请输入不超过 120 个字符的显示名称")
	}
	return nil
}

// ValidateEditDirectory 在重放回执前检查当前的新源授权，不访问云端对象。
func (s *DatasetService) ValidateEditDirectory(ctx context.Context, input Edit) error {
	if _, err := consoleDatasetIdentity(ctx); err != nil {
		return err
	}
	if err := validateMetadata(input.Metadata); err != nil {
		return err
	}
	directory := input.Directory
	if !directory.Previous.Valid() || directory.Previous == directory.Location {
		return domain.Problem("INVALID_INPUT", "directory", "请选择不同的录制目录")
	}
	return s.validateDirectorySelection(ctx, Registration{Format: LeRobotV3, Location: &directory.Location}, directory.Revision)
}

// PrepareEditDirectory 在事务外重新检查完整录制，不能提交过期预检。
func (s *DatasetService) PrepareEditDirectory(ctx context.Context, id string, input Edit) (RecordingEdit, error) {
	item, err := s.Detail(ctx, id)
	if err != nil {
		return RecordingEdit{}, err
	}
	directory := input.Directory
	if item.Source != SourceKodo || item.PublishedResult || item.Format != LeRobotV3 || item.Location != directory.Previous {
		return RecordingEdit{}, DirectoryEditConflict()
	}
	selection := Registration{Format: item.Format, Location: &directory.Location}
	prepared, err := s.prepareSelection(ctx, selection, directory.Revision)
	if err != nil {
		return RecordingEdit{}, err
	}
	return RecordingEdit{Metadata: input.Metadata, Previous: directory.Previous, Location: directory.Location, Episodes: prepared.episodes}, nil
}

// CommitEditDirectory 在回执事务内提交通过预检的录制更换。
func (s *DatasetService) CommitEditDirectory(ctx context.Context, id string, input RecordingEdit) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	return s.repository.UpdateRecording(ctx, identity.WorkspaceID, id, input)
}

// DirectoryEditConflict 表示登记不支持换绑，或打开弹窗后的原目录已变化。
func DirectoryEditConflict() error {
	return domain.Problem("CONFLICT", "directory", "只有仍指向原目录的普通录制可以换绑，请刷新列表后重试")
}

// Delete 移除指定登记，不触碰存储对象；由仓储保护已有引用。
func (s *DatasetService) Delete(ctx context.Context, id string) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	return s.repository.DeleteDataset(ctx, identity.WorkspaceID, id)
}
