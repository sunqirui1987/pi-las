// 本文件集中维护平台账号和多端登录凭证的条件读写。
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

// AccountRepository 持久化账号与独立登录凭证。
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

// InsertPlatformAdmin 串行化首次管理员初始化，已有管理员时不改动任何账号。
func (r *AccountRepository) InsertPlatformAdmin(ctx context.Context, user *entity.User) error {
	const bootstrapLockID int64 = 189721442
	return r.database.Transaction(ctx, func(txCtx context.Context) error {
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
		return r.InsertUser(txCtx, user)
	})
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

// IssueSession 与改密及停用串行，复核登录期间验证过的密码，保留其他有效登录。
func (r *AccountRepository) IssueSession(ctx context.Context, userID string, verifiedHash []byte, digest string, expiresAt time.Time) error {
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		var user entity.User
		err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND NOT disabled AND password_hash = ?", userID, verifiedHash).Take(&user).Error
		if err != nil {
			return accountLookupError("复核登录账号", err)
		}
		if err := tx.Where("user_id = ? AND expires_at <= ?", userID, time.Now()).Delete(&entity.AuthKey{}).Error; err != nil {
			return databaseError("清理过期登录凭证", err)
		}
		return accountLookupError("签发登录凭证", tx.Create(&entity.AuthKey{UserID: userID, Digest: digest, ExpiresAt: expiresAt}).Error)
	})
}

// activeSession 同时核对登录凭证和当前账号状态，只从数据库推导身份。
func (r *AccountRepository) activeSession(ctx context.Context, digest string, now time.Time) *gorm.DB {
	db := r.database.Session(ctx)
	owner := db.Model(&entity.AuthKey{}).Select("user_id").Where("digest = ? AND expires_at > ?", digest, now)
	return db.Model(&entity.User{}).Where("id IN (?) AND NOT disabled", owner)
}

// SessionUser 读取有效登录对应的账号资料。
func (r *AccountRepository) SessionUser(ctx context.Context, digest string, now time.Time) (entity.User, error) {
	var user entity.User
	err := r.activeSession(ctx, digest, now).Select(accountProfileColumns).Take(&user).Error
	return user, accountLookupError("校验登录凭证", err)
}

// SessionPasswordHash 仅为当前登录读取本人密码摘要。
func (r *AccountRepository) SessionPasswordHash(ctx context.Context, userID, digest string) ([]byte, error) {
	var user entity.User
	err := r.activeSession(ctx, digest, time.Now()).Where("id = ?", userID).Select("password_hash").Take(&user).Error
	return user.PasswordHash, accountLookupError("读取本人密码摘要", err)
}

// ChangePassword 加锁后再次确认凭证有效，避免并发改密后旧凭证继续写入。
func (r *AccountRepository) ChangePassword(ctx context.Context, userID, digest string, hash []byte) error {
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		var user entity.User
		if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND NOT disabled", userID).Take(&user).Error; err != nil {
			return accountLookupError("锁定改密账号", err)
		}
		var key entity.AuthKey
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND digest = ? AND expires_at > ?", userID, digest, time.Now()).Take(&key).Error; err != nil {
			return accountLookupError("复核改密凭证", err)
		}
		if err := accountUpdateError("修改本人密码", tx.Model(&user).Update("password_hash", hash)); err != nil {
			return err
		}
		return r.revokeAll(ctx, userID)
	})
}

// ResetMemberPassword 同时撤销该成员在所有设备上的登录。
func (r *AccountRepository) ResetMemberPassword(ctx context.Context, userID string, hash []byte) error {
	return r.updateMember(ctx, userID, map[string]any{"password_hash": hash}, true)
}

// updateMember 密码重置、停用与撤销全部登录必须同时提交。
func (r *AccountRepository) updateMember(ctx context.Context, id string, changes map[string]any, revoke bool) error {
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		result := r.database.Session(ctx).Model(&entity.User{}).Where("id = ? AND role = ?", id, account.Member).Updates(changes)
		if err := accountUpdateError("更新成员账号", result); err != nil {
			return err
		}
		if revoke {
			return r.revokeAll(ctx, id)
		}
		return nil
	})
}

func (r *AccountRepository) revokeAll(ctx context.Context, userID string) error {
	return accountLookupError("撤销账号全部登录凭证", r.database.Session(ctx).Where("user_id = ?", userID).Delete(&entity.AuthKey{}).Error)
}

// RevokeSession 幂等退出，只删除当前 AuthKey。
func (r *AccountRepository) RevokeSession(ctx context.Context, digest string) error {
	return accountLookupError("撤销登录凭证", r.database.Session(ctx).Where("digest = ?", digest).Delete(&entity.AuthKey{}).Error)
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
	return r.updateMember(ctx, id, map[string]any{"disabled": disabled}, disabled)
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
