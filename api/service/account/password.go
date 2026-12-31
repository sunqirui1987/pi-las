// 本文件管理本人改密与管理员重设普通成员密码，复用账号创建的密码规则。
package account

import (
	"context"
	"crypto/sha512"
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
	if !passwordMatches(hash, current) {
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

// validatePassword 统一校验控制台和部署终端可输入的文本，保留有效密码中的空格。
func validatePassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return domain.Problem("INVALID_INPUT", "password", "密码不能全为空白字符")
	}
	if !utf8.ValidString(password) || strings.ContainsAny(password, "\x00\r\n") {
		return domain.Problem("INVALID_INPUT", "password", "密码必须是有效文本，不能包含空字符或换行")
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

// bcryptInput 只对超出 bcrypt 输入上限的密码预散列，保留完整内容的影响。
// 0xff 不会出现在合法 UTF-8 文本中，避免摘要与直接输入的短密码混用。
func bcryptInput(password string) []byte {
	const bcryptLimit = 72
	if len(password) <= bcryptLimit {
		return []byte(password)
	}
	digest := sha512.Sum384([]byte(password))
	return append([]byte{0xff}, digest[:]...)
}

// passwordMatches 让登录和改密使用相同的输入规则，校验失败时不暴露摘要。
func passwordMatches(hash []byte, password string) bool {
	if password == "" || !utf8.ValidString(password) {
		return false
	}
	return bcrypt.CompareHashAndPassword(hash, bcryptInput(password)) == nil
}

// generatePasswordHash 为已经校验的口令生成摘要，单次恢复进程只执行一次。
func generatePasswordHash(password string) ([]byte, error) {
	hash, err := bcrypt.GenerateFromPassword(bcryptInput(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errors.New("无法生成账号密码摘要")
	}
	return hash, nil
}
