// 本文件负责登录校验和控制台会话的发放、读取与撤销。
package account

import (
	"context"

	"errors"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

const (
	// 固定成本的占位摘要只用于未知账号的比较，永远不会获发会话。
	missingUserHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
)

// VerifyMember 为本机导入命令验证成员，不创建或覆盖浏览器会话。
func (s *AccountService) VerifyMember(ctx context.Context, email, password string) (Profile, error) {
	user, err := s.verifyCredentials(ctx, email, password)
	if err != nil {
		return Profile{}, err
	}
	return profile(user), nil
}

// verifyCredentials 对未知邮箱、已停用账号和错误密码使用同一诊断。
func (s *AccountService) verifyCredentials(ctx context.Context, email, password string) (entity.User, error) {
	if len(email) > 254 || len(password) == 0 {
		return entity.User{}, invalidLogin()
	}
	if err := s.acquirePasswordSlot(ctx); err != nil {
		return entity.User{}, err
	}
	defer func() {
		<-s.passwordSlots
	}()
	user, err := s.repository.UserByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
	if err != nil && !errors.Is(err, ErrMissing) {
		return entity.User{}, err
	}
	hash := user.PasswordHash
	if errors.Is(err, ErrMissing) {
		hash = []byte(missingUserHash)
	}
	if !passwordMatches(hash, password) || user.Disabled || user.ID == "" {
		return entity.User{}, invalidLogin()
	}
	return user, nil
}

// LoginKey 原值仅在成功登录时交付一次。
type LoginKey struct {
	Key       string    `json:"auth_key"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Login 验证邮箱和密码；未知、停用或密码错误使用相同诊断。
func (s *AccountService) Login(ctx context.Context, email, password string) (Profile, LoginKey, error) {
	user, err := s.verifyCredentials(ctx, email, password)
	if err != nil {
		return Profile{}, LoginKey{}, err
	}
	if s.signer == nil {
		return Profile{}, LoginKey{}, errors.New("登录服务未配置")
	}
	expiresAt := time.Now().UTC().Truncate(time.Second).Add(SessionLifetime)
	token, err := s.signer.Issue(user.ID, expiresAt)
	if err != nil {
		return Profile{}, LoginKey{}, errors.New("无法签发登录凭证")
	}
	if err := s.repository.IssueSession(ctx, user.ID, user.PasswordHash, auth.TokenDigest(token), expiresAt); err != nil {
		if errors.Is(err, ErrMissing) {
			return Profile{}, LoginKey{}, invalidLogin()
		}
		return Profile{}, LoginKey{}, err
	}
	return profile(user), LoginKey{Key: token, ExpiresAt: expiresAt}, nil
}

// Current 返回未过期会话的当前账号信息，失效不降级到静态凭证。
func (s *AccountService) Current(ctx context.Context, token string) (Profile, error) {
	if len(token) == 0 || len(token) > 2048 || s.signer == nil {
		return Profile{}, invalidSession()
	}
	subject := s.signer.Subject(token)
	if subject == "" {
		return Profile{}, invalidSession()
	}
	user, err := s.repository.SessionUser(ctx, auth.TokenDigest(token), time.Now())
	if errors.Is(err, ErrMissing) {
		return Profile{}, invalidSession()
	}
	if err != nil {
		return Profile{}, err
	}
	if user.ID != subject {
		return Profile{}, invalidSession()
	}
	return profile(user), nil
}

// Logout 撤销当前会话；已失效会话可重复退出。
func (s *AccountService) Logout(ctx context.Context, token string) error {
	if token == "" || len(token) > 2048 {
		return nil
	}
	return s.repository.RevokeSession(ctx, auth.TokenDigest(token))
}

// acquirePasswordSlot 拒绝超出当前散列并发预算的请求，避免堆积。
func (s *AccountService) acquirePasswordSlot(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.passwordSlots <- struct{}{}:
		return nil
	default:
		return domain.Problem("LOGIN_BUSY", "", "认证请求较多，请稍后重试")
	}
}

// invalidLogin 避免公开账号是否存在或已停用。
func invalidLogin() error {
	return domain.Problem("UNAUTHENTICATED", "", "邮箱或密码不正确")
}

// invalidSession 表示浏览器需要重新登录。
func invalidSession() error {
	return domain.Problem("UNAUTHENTICATED", "", "请登录后继续")
}
