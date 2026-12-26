// 本文件维护客户 API Key 的签发、认证和撤销。
package store

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ProjectTokenRepository 统一客户令牌的管理与认证查询。
type ProjectTokenRepository struct {
	database *Database
}

// NewProjectTokenRepository 使用入口注入的连接。
func NewProjectTokenRepository(database *Database) *ProjectTokenRepository {
	return &ProjectTokenRepository{database: database}
}

// ProjectIdentity 仅验证当前工作台签发的凭证，不升级历史个人令牌。
func (r *ProjectTokenRepository) ProjectIdentity(ctx context.Context, digest string) (auth.Identity, error) {
	var token entity.ProjectToken
	err := r.database.Session(ctx).Select("id", "project_id", "client_type").
		Where("digest = ? AND project_id = ? AND client_type = ?", digest, domain.WorkspaceID, auth.ProjectTokenClientType).Take(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.Identity{}, auth.InvalidProjectToken()
	}
	if err != nil {
		return auth.Identity{}, databaseError("校验客户令牌", err)
	}
	return projectTokenIdentity(token), nil
}

// ResolveToken 为后台按原 Key 标识重新解析当前授权，不保存或使用明文。
func (r *ProjectTokenRepository) ResolveToken(ctx context.Context, id, scope string) (auth.Identity, error) {
	if scope != domain.WorkspaceID {
		return auth.Identity{}, auth.InvalidProjectToken()
	}
	var token entity.ProjectToken
	query := r.database.Session(ctx).Select("id", "project_id", "client_type").
		Where("project_id = ? AND id = ? AND client_type = ?", scope, id, auth.ProjectTokenClientType)
	if r.database.InTransaction(ctx) {
		// 发布结果和撤销 Key 以数据库提交顺序裁决。
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := query.Take(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.Identity{}, auth.InvalidProjectToken()
	}
	if err != nil {
		return auth.Identity{}, databaseError("重新校验客户 API Key", err)
	}
	return projectTokenIdentity(token), nil
}

// projectTokenIdentity 投影当前授权，后台与 Bearer 请求保留相同身份类型。
func projectTokenIdentity(token entity.ProjectToken) auth.Identity {
	return auth.Identity{Subject: token.ID, ProjectID: token.ProjectID, Actions: []string{authz.ExecuteClient}, Kind: auth.ProjectToken}
}

// Insert 创建令牌摘要，调用方在提交成功后才可返回明文。
func (r *ProjectTokenRepository) Insert(ctx context.Context, token *entity.ProjectToken) error {
	if err := r.database.Session(ctx).Create(token).Error; err != nil {
		return databaseError("签发客户 API Key", err)
	}
	return nil
}

// List 读取指定项目的令牌元数据，不读取凭证摘要。
func (r *ProjectTokenRepository) List(ctx context.Context, projectID string) ([]entity.ProjectToken, error) {
	rows := []entity.ProjectToken{}
	err := r.database.Session(ctx).Select("id", "name", "created_at").
		Where("project_id = ? AND client_type = ?", projectID, auth.ProjectTokenClientType).Order("created_at, id").Find(&rows).Error
	if err != nil {
		return nil, databaseError("列举客户 API Key", err)
	}
	return rows, nil
}

// Revoke 按项目删除凭证摘要，后续请求不再通过认证。
func (r *ProjectTokenRepository) Revoke(ctx context.Context, projectID, id string) error {
	result := r.database.Session(ctx).
		Where("project_id = ? AND id = ? AND client_type = ?", projectID, id, auth.ProjectTokenClientType).
		Delete(&entity.ProjectToken{})
	if result.Error != nil {
		return databaseError("撤销客户 API Key", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.Problem("NOT_FOUND", "token_id", "未找到该客户 API Key")
	}
	return nil
}
