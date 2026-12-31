// 本文件管理本人改密与管理员重设普通成员密码，复用账号创建的密码规则。
package account

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"golang.org/x/crypto/bcrypt"
)

// ChangePassword 只允许当前会话修改本人密码，目标账号来自认证上下文。
func (s *AccountService) ChangePassword(ctx context.Context, token, current, password string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	digest := auth.TokenDigest(token)
	hash, err := s.repository.SessionPasswordHash(ctx, actor.Subject, digest)
	if errors.Is(err, ErrMissing) {
		return invalidSession()
	}
	if err != nil {
		return err
	}
	if err := s.verifyCurrentPassword(ctx, hash, current); err != nil {
		return err
	}
	if current == password {
		return domain.Problem("INVALID_INPUT", "password", "新密码不能与当前密码相同")
	}
	replacement, err := s.hashPassword(ctx, password)
	if err != nil {
		return err
	}
	err = s.repository.ChangePassword(ctx, actor.Subject, digest, replacement)
	if errors.Is(err, ErrMissing) {
		return invalidSession()
	}
	return err
}

// verifyCurrentPassword 与登录共享散列并发额度，校验失败时保留当前会话。
func (s *AccountService) verifyCurrentPassword(ctx context.Context, hash []byte, current string) error {
	if err := s.acquirePasswordSlot(ctx); err != nil {
		return err
	}
	defer func() {
		<-s.passwordSlots
	}()
	if len(current) == 0 || len(current) > maxPasswordBytes || bcrypt.CompareHashAndPassword(hash, []byte(current)) != nil {
		return domain.Problem("INVALID_INPUT", "current_password", "当前密码不正确")
	}
	return nil
}

// ResetMemberPassword 允许管理员为普通成员设置新密码，不能绕过本人改密校验。
func (s *AccountService) ResetMemberPassword(ctx context.Context, userID, password string) error {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return err
	}
	hash, err := s.hashPassword(ctx, password)
	if err != nil {
		return err
	}
	err = s.repository.ResetMemberPassword(ctx, userID, hash)
	if errors.Is(err, ErrMissing) {
		return domain.Problem("NOT_FOUND", "user_id", "未找到可修改的成员账号")
	}
	return err
}

// validatePassword 统一检查控制台与部署终端的密码长度，保留有效密码中的空格。
func validatePassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return domain.Problem("INVALID_INPUT", "password", "密码不能全为空白字符")
	}
	if utf8.RuneCountInString(password) < minPasswordRunes || len(password) > maxPasswordBytes {
		return domain.Problem("INVALID_INPUT", "password", "密码至少 12 个字符，且不超过 72 字节")
	}
	return nil
}

// hashPassword 控制网关并发散列额度，在占用槽位前先校验密码。
func (s *AccountService) hashPassword(ctx context.Context, password string) ([]byte, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	if err := s.acquirePasswordSlot(ctx); err != nil {
		return nil, err
	}
	defer func() {
		<-s.passwordSlots
	}()
	return generatePasswordHash(password)
}

// generatePasswordHash 为已经校验的口令生成摘要，单次恢复进程只执行一次。
func generatePasswordHash(password string) ([]byte, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errors.New("无法生成账号密码摘要")
	}
	return hash, nil
}
