// 本文件维护邀请核销和成员创建的原子边界。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"gorm.io/gorm"
)

// InsertInvitation 持久化摘要和期限；仓储不接收邀请明文。
func (r *AccountRepository) InsertInvitation(ctx context.Context, invitation *entity.Invitation) error {
	return accountLookupError("签发成员邀请", r.database.Session(ctx).Create(invitation).Error)
}

// PendingInvitation 在散列密码前筛掉无效邀请，不占用锁。
func (r *AccountRepository) PendingInvitation(ctx context.Context, digest string, now time.Time) (entity.Invitation, error) {
	var invitation entity.Invitation
	err := r.database.Session(ctx).
		Where("digest = ? AND accepted_at IS NULL AND expires_at > ?", digest, now).
		Take(&invitation).Error
	return invitation, accountLookupError("检查成员邀请", err)
}

// AcceptInvitation 仅允许一个并发请求核销；插入失败会回滚核销。
func (r *AccountRepository) AcceptInvitation(ctx context.Context, digest string, user *entity.User, now time.Time) error {
	return r.database.Session(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&entity.Invitation{}).
			Where("digest = ? AND email = ? AND accepted_at IS NULL AND expires_at > ?", digest, user.Email, now).
			Update("accepted_at", now)
		if result.Error != nil {
			return databaseError("核销成员邀请", result.Error)
		}
		if result.RowsAffected != 1 {
			return account.ErrMissing
		}
		err := tx.Create(user).Error
		var state sqlState
		if errors.As(err, &state) && state.SQLState() == "23505" {
			return domain.Problem("CONFLICT", "email", "该邮箱已拥有账号")
		}
		return accountLookupError("创建受邀成员", err)
	})
}
