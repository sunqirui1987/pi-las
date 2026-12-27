// 本文件将共享待绑定记录一次性变为可读目录引用。
package dataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// DirectoryBinding 指定目录和基于该记录格式取得的预检修订。
type DirectoryBinding struct {
	Location kodo.Location `json:"location"`
	Revision string        `json:"input_revision"`
}

// ValidateBinding 在回执重放前校验共享身份和现行目录授权。
func (s *DatasetService) ValidateBinding(ctx context.Context, id string, input DirectoryBinding) (Registration, error) {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return Registration{}, err
	}
	item, err := s.repository.Dataset(ctx, identity.WorkspaceID, id)
	if err != nil {
		return Registration{}, err
	}
	registration := Registration{Format: item.Format, Location: &input.Location}
	if err := s.validateDirectorySelection(ctx, registration, input.Revision); err != nil {
		return Registration{}, err
	}
	return registration, nil
}

// PrepareBinding 只为待绑定记录访问 Kodo，并在事务开始前复核内容。
func (s *DatasetService) PrepareBinding(ctx context.Context, id string, input DirectoryBinding, registration Registration) (PreparedImport, error) {
	item, err := s.Detail(ctx, id)
	if err != nil {
		return PreparedImport{}, err
	}
	if item.Source != SourceUnbound {
		return PreparedImport{}, BindingConflict()
	}
	return s.prepareSelection(ctx, registration, input.Revision)
}

// CommitBinding 在回执事务内重新授权，并以条件更新裁决并发绑定。
func (s *DatasetService) CommitBinding(ctx context.Context, id string, prepared PreparedImport) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	input := prepared.registration
	if err := s.ValidateRegistration(ctx, input); err != nil {
		return err
	}
	return s.repository.BindDataset(ctx, identity.WorkspaceID, id, input.Format, *input.Location, prepared.episodes)
}

// BindingConflict 表示已有目录或记录的用途不允许绑定。
func BindingConflict() error {
	return domain.Problem("CONFLICT", "dataset_id", "只有待绑定的数据集可以绑定目录，请刷新详情")
}
