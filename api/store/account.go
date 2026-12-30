// 本文件集中维护平台账号和单会话的条件读写。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AccountRepository 持久化账号与用户行中的单会话状态。
type AccountRepository struct {
	database *Database
}

// NewAccountRepository 使用共享数据库，不另开连接池。
func NewAccountRepository(database *Database) *AccountRepository {
	return &AccountRepository{database: database}
}

// HasPlatformAdmin 检查显式初始化是否已完成，不读取账号资料。
func (r *AccountRepository) HasPlatformAdmin(ctx context.Context) (bool, error) {
	var count int64
	err := r.database.Session(ctx).Model(&entity.User{}).
		Where("role = ?", account.PlatformAdmin).Count(&count).Error
	return count != 0, accountLookupError("确认平台管理员", err)
}

// InsertPlatformAdmin 将部署命令和首次网页设置串行化，已存在管理员时不改动任何账号。
func (r *AccountRepository) InsertPlatformAdmin(ctx context.Context, user *entity.User) (bool, error) {
	const bootstrapLockID int64 = 189721442
	created := false
	err := r.database.Transaction(ctx, func(txCtx context.Context) error {
		// 空表没有可锁定的账号行，GORM 无法表达 PostgreSQL 事务级锁。
		// 该锁仅串行化同一数据库的首次初始化，提交或回滚后自动释放。
		tx := r.database.Session(txCtx)
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", bootstrapLockID).Error; err != nil {
			return databaseError("锁定首次管理员设置", err)
		}
		exists, err := r.HasPlatformAdmin(txCtx)
		if err != nil || exists {
			return err
		}
		if err := r.InsertUser(txCtx, user); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

// InsertUser 使用邮箱唯一索引处理并发创建，不覆盖已有密码或启停状态。
func (r *AccountRepository) InsertUser(ctx context.Context, user *entity.User) error {
	result := r.database.Session(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "email"}},
		DoNothing: true,
	}).Create(user)
	if result.Error != nil {
		return databaseError("创建工作台账号", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.Problem("CONFLICT", "email", "该邮箱已拥有账号")
	}
	return nil
}

// UserByEmail 查找登录所需的密码摘要及账号状态。
func (r *AccountRepository) UserByEmail(ctx context.Context, email string) (entity.User, error) {
	var user entity.User
	err := r.database.Session(ctx).Where("email = ?", email).Take(&user).Error
	return user, accountLookupError("查询登录账号", err)
}

// IssueSession 发放时复核已验证的密码摘要，防止并发改密后旧密码仍能登录。
func (r *AccountRepository) IssueSession(ctx context.Context, userID string, verifiedHash []byte, digest string, expiresAt time.Time) error {
	result := r.database.Session(ctx).Model(&entity.User{}).
		Where("id = ? AND disabled = ? AND password_hash = ?", userID, false, verifiedHash).
		Updates(map[string]any{"auth_key": digest, "auth_expires_at": expiresAt})
	return accountUpdateError("发放控制台会话", result)
}

// SessionUser 只接受当前、未过期且启用账号的摘要，不读取密码列。
func (r *AccountRepository) SessionUser(ctx context.Context, digest string, now time.Time) (entity.User, error) {
	var user entity.User
	err := r.database.Session(ctx).Model(&entity.User{}).Select(accountProfileColumns).
		Where("auth_key = ? AND auth_expires_at > ? AND disabled = ?", digest, now, false).
		Take(&user).Error
	return user, accountLookupError("校验控制台会话", err)
}

// SessionPasswordHash 仅在校验本人当前密码时读取密码摘要。
func (r *AccountRepository) SessionPasswordHash(ctx context.Context, userID, digest string) ([]byte, error) {
	var user entity.User
	err := r.activeSession(ctx, userID, digest).Select("password_hash").Take(&user).Error
	return user.PasswordHash, accountLookupError("读取本人密码摘要", err)
}

// activeSession 将本人改密限定在同一账号和未撤销的有效会话内。
func (r *AccountRepository) activeSession(ctx context.Context, userID, digest string) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.User{}).
		Where("id = ? AND auth_key = ? AND auth_expires_at > ? AND disabled = ?", userID, digest, time.Now(), false)
}

// ChangePassword 散列期间退出、重新登录或被重设密码都会使原会话失效。
func (r *AccountRepository) ChangePassword(ctx context.Context, userID, digest string, hash []byte) error {
	result := r.activeSession(ctx, userID, digest).Updates(passwordChanges(hash))
	return accountUpdateError("修改本人密码", result)
}

// ResetMemberPassword 通过角色条件排除管理员，不改变成员启停状态。
func (r *AccountRepository) ResetMemberPassword(ctx context.Context, userID string, hash []byte) error {
	result := r.database.Session(ctx).Model(&entity.User{}).
		Where("id = ? AND role = ?", userID, account.Member).
		Updates(passwordChanges(hash))
	return accountUpdateError("重设成员密码", result)
}

// passwordChanges 将密码变更和旧会话撤销合并为一次条件更新。
func passwordChanges(hash []byte) map[string]any {
	return map[string]any{
		"password_hash":   hash,
		"auth_key":        nil,
		"auth_expires_at": nil,
	}
}

// RevokeSession 只清除匹配摘要的会话；退出旧 Cookie 不会误撤销新会话。
func (r *AccountRepository) RevokeSession(ctx context.Context, digest string) error {
	err := r.database.Session(ctx).Model(&entity.User{}).Where("auth_key = ?", digest).
		Updates(map[string]any{"auth_key": nil, "auth_expires_at": nil}).Error
	return accountLookupError("撤销控制台会话", err)
}

// accountProfileColumns 限定公开投影使用的数据库列。
const accountProfileColumns = "id, email, name, role, disabled, created_at"

// ListUsers 读取平台目录所需的账号公开资料。
func (r *AccountRepository) ListUsers(ctx context.Context) ([]entity.User, error) {
	var users []entity.User
	err := r.database.Session(ctx).Select(accountProfileColumns).
		Order("created_at, id").Find(&users).Error
	return users, accountLookupError("列举平台账号", err)
}

// SetUserDisabled 只更新普通账号；停用时原子清除会话。
func (r *AccountRepository) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	changes := map[string]any{"disabled": disabled}
	if disabled {
		changes["auth_key"] = nil
		changes["auth_expires_at"] = nil
	}
	result := r.database.Session(ctx).Model(&entity.User{}).
		Where("role = ? AND id = ?", account.Member, id).Updates(changes)
	return accountUpdateError("更新成员状态", result)
}

// accountLookupError 区分记录缺失与存储故障，不附带查询参数。
func accountLookupError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return account.ErrMissing
	}
	return databaseError(operation, err)
}

// accountUpdateError 识别写入时账号已不可用的情况。
func accountUpdateError(operation string, result *gorm.DB) error {
	if result.Error != nil {
		return databaseError(operation, result.Error)
	}
	if result.RowsAffected == 0 {
		return account.ErrMissing
	}
	return nil
}

// UserByID 读取账号的公开资料与启停状态，用于后台重新授权。
func (r *AccountRepository) UserByID(ctx context.Context, userID string) (entity.User, error) {
	var user entity.User
	query := r.database.Session(ctx).Select(accountProfileColumns).Where("id = ?", userID)
	if r.database.InTransaction(ctx) {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := query.Take(&user).Error
	return user, accountLookupError("查询资源所属账号", err)
}
