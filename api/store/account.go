package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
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

// InsertUser 保存账号并回填创建时间；唯一约束处理并发创建冲突。
func (r *AccountRepository) InsertUser(ctx context.Context, user *entity.User) error {
	db := r.database.Session(ctx)
	if user.Role == account.PlatformAdmin {
		// 并发初始化可能先命中邮箱或角色唯一索引。仅在确认已有管理员时视为重放。
		result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(user)
		if result.Error != nil {
			return databaseError("初始化平台管理员", result.Error)
		}
		if result.RowsAffected == 1 {
			return nil
		}
		exists, err := r.HasPlatformAdmin(ctx)
		if err != nil || exists {
			return err
		}
		return domain.Problem("CONFLICT", "email", "该邮箱已使用")
	}
	err := db.Create(user).Error
	if err == nil {
		return nil
	}
	if logging.SQLState(err) == "23505" {
		return domain.Problem("CONFLICT", "email", "该邮箱已使用，或平台管理员已存在")
	}
	return databaseError("创建账号", err)
}

// UserByEmail 查找登录所需的密码摘要及账号状态。
func (r *AccountRepository) UserByEmail(ctx context.Context, email string) (entity.User, error) {
	var user entity.User
	err := r.database.Session(ctx).Where("email = ?", email).Take(&user).Error
	return user, accountLookupError("查询登录账号", err)
}

// IssueSession 仅给仍启用的账号发放会话；覆盖旧摘要与写入新期限是同一条更新。
func (r *AccountRepository) IssueSession(ctx context.Context, userID, digest string, expiresAt time.Time) error {
	result := r.database.Session(ctx).Model(&entity.User{}).
		Where("id = ? AND disabled = ?", userID, false).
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
