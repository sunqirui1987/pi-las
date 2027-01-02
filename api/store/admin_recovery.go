// 本文件处理部署者发起的管理员恢复，不提供成员编辑或角色变更。
package store

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"gorm.io/gorm/clause"
)

// RecoverAdmin 锁定启用管理员并在同一事务内替换凭证，邮箱冲突时保留原会话。
func (r *AccountRepository) RecoverAdmin(ctx context.Context, currentEmail, newEmail string, hash []byte) error {
	return r.database.Transaction(ctx, func(txCtx context.Context) error {
		tx := r.database.Session(txCtx)
		query := tx.Model(&entity.User{}).Where("role = ? AND disabled = ?", account.PlatformAdmin, false)
		if currentEmail != "" {
			query = query.Where("email = ?", currentEmail)
		}
		// 只取两个标识就能拒绝歧义，不读取密码或会话内容。
		var users []entity.User
		err := query.Select("id").Order("id").Limit(2).
			Clauses(clause.Locking{Strength: "UPDATE"}).Find(&users).Error
		if err != nil {
			return databaseError("锁定待恢复管理员", err)
		}
		if len(users) == 0 {
			return domain.Problem("NOT_FOUND", "current_email", "没有匹配的启用管理员，请核对原邮箱")
		}
		if len(users) != 1 {
			return domain.Problem("CONFLICT", "current_email", "存在多位管理员，请指定原管理员邮箱")
		}
		changes := map[string]any{"password_hash": hash}
		if newEmail != "" {
			changes["email"] = newEmail
		}
		result := tx.Model(&entity.User{}).
			Where("id = ? AND role = ? AND disabled = ?", users[0].ID, account.PlatformAdmin, false).
			Updates(changes)
		if logging.SQLState(result.Error) == "23505" {
			return domain.Problem("CONFLICT", "new_email", "新邮箱已被占用，请换一个邮箱")
		}
		if err := accountUpdateError("恢复平台管理员登录信息", result); err != nil {
			return err
		}
		return r.revokeAll(txCtx, users[0].ID)
	})
}
