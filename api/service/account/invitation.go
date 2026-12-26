// 本文件处理一次性成员邀请的签发与兑换，不签发登录会话。
package account

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// invitationLifetime 是生成邀请后的绝对有效期。
const invitationLifetime = 24 * time.Hour

// IssuedInvitation 只在签发成功时投影一次明文，不用于列表或日志。
type IssuedInvitation struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AcceptInput 只接受邀请凭证和账号设置；邮箱由邀请固定。
type AcceptInput struct {
	Token    string `json:"token"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// IssueInvitation 为管理员指定的邮箱生成一次性邀请。
func (s *AccountService) IssueInvitation(ctx context.Context, rawEmail string) (IssuedInvitation, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.Kind != auth.ConsoleSession || identity.Role != PlatformAdmin {
		return IssuedInvitation{}, domain.Problem("FORBIDDEN", "", "仅管理员可签发成员邀请")
	}
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return IssuedInvitation{}, err
	}
	if _, err := s.repository.UserByEmail(ctx, email); !errors.Is(err, ErrMissing) {
		if err != nil {
			return IssuedInvitation{}, err
		}
		return IssuedInvitation{}, domain.Problem("CONFLICT", "email", "该邮箱已拥有账号")
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return IssuedInvitation{}, errors.New("无法生成邀请凭证")
	}
	token := hex.EncodeToString(random[:])
	invitation := entity.Invitation{
		Digest:    sessionDigest(token),
		Email:     email,
		IssuedBy:  identity.Subject,
		ExpiresAt: time.Now().Add(invitationLifetime),
	}
	if err := s.repository.InsertInvitation(ctx, &invitation); err != nil {
		return IssuedInvitation{}, err
	}
	return IssuedInvitation{Token: token, ExpiresAt: invitation.ExpiresAt}, nil
}

// AcceptInvitation 先验证邀请，再设置密码；有效期和单次消费在提交时重新检查。
func (s *AccountService) AcceptInvitation(ctx context.Context, input AcceptInput) error {
	if len(input.Token) != 64 {
		return invalidInvitation()
	}
	digest := sessionDigest(input.Token)
	invitation, err := s.repository.PendingInvitation(ctx, digest, time.Now())
	if errors.Is(err, ErrMissing) {
		return invalidInvitation()
	}
	if err != nil {
		return err
	}
	user, err := s.newUser(ctx, User, CreateInput{
		Name:     input.Name,
		Email:    invitation.Email,
		Password: input.Password,
	})
	if err != nil {
		return err
	}
	err = s.repository.AcceptInvitation(ctx, invitation.Digest, &user, time.Now())
	if errors.Is(err, ErrMissing) {
		return invalidInvitation()
	}
	return err
}

// invalidInvitation 使用相同的公开诊断处理未知、过期和已使用凭证。
func invalidInvitation() error {
	return domain.Problem("INVALID_INPUT", "token", "邀请链接无效、已过期或已使用")
}
