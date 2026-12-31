// 本文件维护客户 API Key 的签发、认证和撤销。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ClientTokenRepository 统一客户令牌的管理与认证查询。
type ClientTokenRepository struct {
	database *Database
}

// NewClientTokenRepository 使用入口注入的连接。
func NewClientTokenRepository(database *Database) *ClientTokenRepository {
	return &ClientTokenRepository{database: database}
}

// ClientIdentity 从共享工作台按摘要查询客户凭证。
func (r *ClientTokenRepository) ClientIdentity(ctx context.Context, digest string) (auth.Identity, error) {
	var token entity.ClientToken
	err := r.database.Session(ctx).Select("id", "workspace_id").
		Where("workspace_id = ? AND digest = ?", domain.WorkspaceID, digest).Take(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.Identity{}, auth.InvalidClientToken()
	}
	if err != nil {
		return auth.Identity{}, databaseError("校验客户令牌", err)
	}
	return clientTokenIdentity(token), nil
}

// ResolveToken 为后台按原 Key 标识重新解析当前授权，不保存或使用明文。
func (r *ClientTokenRepository) ResolveToken(ctx context.Context, id, scope string) (auth.Identity, error) {
	if scope != domain.WorkspaceID {
		return auth.Identity{}, auth.InvalidClientToken()
	}
	var token entity.ClientToken
	query := r.database.Session(ctx).Select("id", "workspace_id").
		Where("workspace_id = ? AND id = ?", scope, id)
	if r.database.InTransaction(ctx) {
		// 发布结果和撤销 Key 以数据库提交顺序裁决。
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := query.Take(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.Identity{}, auth.InvalidClientToken()
	}
	if err != nil {
		return auth.Identity{}, databaseError("重新校验客户 API Key", err)
	}
	return clientTokenIdentity(token), nil
}

// clientTokenIdentity 投影当前授权，后台与 Bearer 请求保留相同身份类型。
func clientTokenIdentity(token entity.ClientToken) auth.Identity {
	return auth.Identity{
		Subject:     token.ID,
		WorkspaceID: token.WorkspaceID,
		Kind:        auth.APIKey,
	}
}

// Insert 创建令牌摘要，调用方在提交成功后才可返回明文。
func (r *ClientTokenRepository) Insert(ctx context.Context, token *entity.ClientToken) error {
	if err := r.database.Session(ctx).Create(token).Error; err != nil {
		return databaseError("签发客户 API Key", err)
	}
	return nil
}

// List 读取指定工作台的令牌元数据，不读取凭证摘要。
func (r *ClientTokenRepository) List(ctx context.Context, workspaceID string) ([]entity.ClientToken, error) {
	rows := []entity.ClientToken{}
	err := r.database.Session(ctx).Select("id", "name", "created_at").
		Where("workspace_id = ?", workspaceID).Order("created_at, id").Find(&rows).Error
	if err != nil {
		return nil, databaseError("列举客户 API Key", err)
	}
	return rows, nil
}

// Revoke 按工作台删除凭证摘要，后续请求不再通过认证。
func (r *ClientTokenRepository) Revoke(ctx context.Context, workspaceID, id string) error {
	result := r.database.Session(ctx).
		Where("workspace_id = ? AND id = ?", workspaceID, id).
		Delete(&entity.ClientToken{})
	if result.Error != nil {
		return databaseError("撤销客户 API Key", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.Problem("NOT_FOUND", "token_id", "未找到该客户 API Key")
	}
	return nil
}

// Display 同一工作台内只读取创建人有权访问的密文；其余记录直接投影为普通元数据。
func (r *ClientTokenRepository) Display(ctx context.Context, actor auth.Identity, id string) ([]entity.ClientToken, error) {
	var rows []entity.ClientToken
	query := r.database.Session(ctx).Where("workspace_id = ?", actor.WorkspaceID)
	if id != "" {
		query = query.Where("id = ?", id)
	}
	if !actor.Admin {
		// 同一查询内按行选择投影，避免逐条查询或将其他成员的密文载入应用内存。
		query = query.Select("id, workspace_id, name, created_at, owner, CASE WHEN owner = ? THEN digest END AS digest, CASE WHEN owner = ? THEN secret_cipher END AS secret_cipher", actor.Subject, actor.Subject)
	}
	if err := query.Order("created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, databaseError("读取工作台凭证展示信息", err)
	}
	return rows, nil
}

// Restore 单次条件更新校验原始摘要，不得覆盖新 Key 或恢复已撤销凭证。
func (r *ClientTokenRepository) Restore(ctx context.Context, scope, id, digest string, encrypted []byte) error {
	result := r.database.Session(ctx).Model(&entity.ClientToken{}).
		Where("workspace_id = ? AND id = ? AND digest = ?", scope, id, digest).
		Where("owner = ? AND secret_cipher IS NULL", "").
		Update("secret_cipher", encrypted)
	if result.Error != nil {
		return databaseError("补存工作台凭证", result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("INVALID_INPUT", "secret", "原值与记录不匹配或此 Key 已更新，请刷新后检查")
	}
	return nil
}
