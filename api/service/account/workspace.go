// 本文件将控制台会话和后台重新授权绑定到同一个工作台。
package account

import (
	"context"
	"errors"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// ResolveWorkspace 供具名操作人的后台任务检查账号状态与共享范围。
func (s *AccountService) ResolveWorkspace(ctx context.Context, userID, scope string) (auth.Identity, error) {
	if scope != domain.WorkspaceID || userID == "" {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前账号无权访问此资源")
	}
	user, err := s.repository.UserByID(ctx, userID)
	if errors.Is(err, ErrMissing) || (err == nil && user.Disabled) {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "操作人账号已不可用")
	}
	if err != nil {
		return auth.Identity{}, err
	}
	return WorkspaceIdentity(profile(user)), nil
}

// WorkspaceIdentity 将已认证成员绑定到唯一工作台，保留真实操作人。
func WorkspaceIdentity(user Profile) auth.Identity {
	return auth.Identity{
		Subject:     user.ID,
		WorkspaceID: domain.WorkspaceID,
		Kind:        auth.ConsoleSession,
		Admin:       user.Role == PlatformAdmin,
	}
}
