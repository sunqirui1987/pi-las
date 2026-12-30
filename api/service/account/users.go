// 本文件负责账号初始化、成员列表与停用时的会话撤销。
package account

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"golang.org/x/crypto/bcrypt"
)

const (
	minPasswordRunes = 12
	maxPasswordBytes = 72 // bcrypt 的输入上限，绝不截断。
)

// CreateInput 是首个平台管理员的初始化表单。
type CreateInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Bootstrap 创建唯一的平台管理员，不会覆盖已有账号。
func (s *AccountService) Bootstrap(ctx context.Context, input CreateInput) error {
	_, err := s.createAdmin(ctx, input)
	return err
}

// createAdmin 复用账号校验和密码散列，已存在时直接返回，最终并发结果以数据库为准。
func (s *AccountService) createAdmin(ctx context.Context, input CreateInput) (bool, error) {
	exists, err := s.repository.HasPlatformAdmin(ctx)
	if err != nil || exists {
		return false, err
	}
	if strings.TrimSpace(input.Password) == "" {
		return false, domain.Problem("INVALID_INPUT", "password", "密码不能全为空白字符")
	}
	user, err := s.newUser(ctx, PlatformAdmin, input)
	if err != nil {
		return false, err
	}
	return s.repository.InsertPlatformAdmin(ctx, &user)
}

// normalizeEmail 校验登录邮箱，不接受显示名或超长地址。
func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return "", domain.Problem("INVALID_INPUT", "email", "请输入有效的邮箱地址")
	}
	return email, nil
}

// newUser 先校验再散列密码，不持有数据库事务或传递原始密码。
func (s *AccountService) newUser(ctx context.Context, role string, input CreateInput) (entity.User, error) {
	name := strings.TrimSpace(input.Name)
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return entity.User{}, err
	}
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsRune(name, 0) {
		return entity.User{}, domain.Problem("INVALID_INPUT", "name", "姓名须为 1 至 80 个字符")
	}
	if utf8.RuneCountInString(input.Password) < minPasswordRunes || len(input.Password) > maxPasswordBytes {
		return entity.User{}, domain.Problem("INVALID_INPUT", "password", "密码至少 12 个字符，且不超过 72 字节")
	}
	if err := s.acquirePasswordSlot(ctx); err != nil {
		return entity.User{}, err
	}
	defer func() {
		<-s.passwordSlots
	}()
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return entity.User{}, errors.New("无法生成账号密码摘要")
	}
	return entity.User{
		ID:           domain.ID("usr_"),
		Role:         role,
		Email:        email,
		Name:         name,
		PasswordHash: hash,
	}, nil
}

// ListUsers 只投影平台用户列表所需信息。
func (s *AccountService) ListUsers(ctx context.Context) ([]Profile, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	users, err := s.repository.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Profile, 0, len(users))
	for _, user := range users {
		result = append(result, profile(user))
	}
	return result, nil
}

// SetUserDisabled 原子更新账号状态和会话，不修改平台账号。
func (s *AccountService) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return err
	}
	err := s.repository.SetUserDisabled(ctx, id, disabled)
	if errors.Is(err, ErrMissing) {
		return domain.Problem("NOT_FOUND", "user_id", "未找到可修改的账号")
	}
	return err
}
