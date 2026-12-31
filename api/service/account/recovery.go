// 本文件仅供部署命令恢复已存在的管理员，不向网关账号服务注入恢复能力。
package account

import (
	"context"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// RecoveryRepository 仅允许按明确的管理员范围原子更新登录凭证。
type RecoveryRepository interface {
	// RecoverAdmin 对唯一目标更新邮箱和密码摘要，并撤销原会话。
	RecoverAdmin(ctx context.Context, currentEmail, newEmail string, hash []byte) error
}

// RecoverAdmin 使用部署进程的数据库权限，空原邮箱只能匹配唯一启用管理员。
func RecoverAdmin(ctx context.Context, repo RecoveryRepository, currentEmail, newEmail, password string) error {
	if currentEmail != "" {
		normalized, err := normalizeEmail(currentEmail)
		if err != nil {
			return domain.Problem("INVALID_INPUT", "current_email", "原管理员邮箱格式不正确")
		}
		currentEmail = normalized
	}
	if newEmail != "" {
		normalized, err := normalizeEmail(newEmail)
		if err != nil {
			return domain.Problem("INVALID_INPUT", "new_email", "新管理员邮箱格式不正确")
		}
		newEmail = normalized
	}
	if strings.ContainsAny(password, "\x00\r\n") {
		return domain.Problem("INVALID_INPUT", "password", "密码不能包含空字符或换行")
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	// 散列计算在事务外完成，不占用管理员行锁。
	hash, err := generatePasswordHash(password)
	if err != nil {
		return err
	}
	return repo.RecoverAdmin(ctx, currentEmail, newEmail, hash)
}
