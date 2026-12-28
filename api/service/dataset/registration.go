// 本文件管理共享数据集的登记信息、查询与删除。
package dataset

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Dataset 暴露登记元数据，不包含 Kodo 授权原点或凭证。
type Dataset struct {
	IsResult    bool             `json:"is_result,omitempty"`
	Result      *ResultSnapshot  `json:"-"`
	Source      Source           `json:"source"`
	Episodes    *int             `json:"episodes,omitempty"`
	ID          string           `json:"dataset_id"`
	Name        string           `json:"name"`
	DisplayName string           `json:"display_name,omitempty"`
	Location    storage.Location `json:"location,omitzero"`
}

// Source 区分登记当前是否指向录制目录。
type Source string

const (
	// SourceKodo 表示登记后仍从原目录读取。
	SourceKodo Source = "KODO"
	// SourceUnbound 表示仅登记名称，尚未绑定录制目录。
	SourceUnbound Source = "UNBOUND"
)

// List 返回当前工作台数据集，可按名称筛选。
func (s *DatasetService) List(ctx context.Context, query string) ([]Dataset, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	return s.repository.Datasets(ctx, identity.WorkspaceID, query)
}

// Detail 读取当前工作台的数据集登记元数据，不访问 Kodo。
func (s *DatasetService) Detail(ctx context.Context, id string) (Dataset, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return Dataset{}, err
	}
	return s.repository.Dataset(ctx, identity.WorkspaceID, id)
}

// Metadata 指定登记名称和可选显示名称，空显示名称恢复按登记名称展示。
type Metadata struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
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
	if !validDatasetName(input.Name) {
		return domain.Problem("INVALID_INPUT", "name", "请输入不超过 120 个字符的数据集名称")
	}
	if input.DisplayName != "" && !validDatasetName(input.DisplayName) {
		return domain.Problem("INVALID_INPUT", "display_name", "请输入不超过 120 个字符的显示名称")
	}
	return nil
}

// Delete 移除指定登记，不触碰存储对象；由仓储保护已有引用。
func (s *DatasetService) Delete(ctx context.Context, id string) error {
	identity, err := consoleDatasetIdentity(ctx)
	if err != nil {
		return err
	}
	return s.repository.DeleteDataset(ctx, identity.WorkspaceID, id)
}

// requireReadable 拒绝预览尚未绑定录制目录的登记。
func (item Dataset) requireReadable() error {
	if item.Source != SourceKodo || !item.Location.Valid() {
		return domain.Problem("NO_ALLOWED_ROUTE", "location", "数据集尚未绑定可读的录制目录")
	}
	return nil
}

// validDatasetName 约束登记名称长度及字符。
func validDatasetName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 120 && !strings.ContainsFunc(name, unicode.IsControl)
}

// consoleDatasetIdentity 限制写操作使用共享工作台中的会话身份。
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
