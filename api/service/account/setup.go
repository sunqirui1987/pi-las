// 本文件限定由实例所有者发起的首位管理员设置，不允许重置或覆盖已有账号。
package account

import (
	"context"
	"crypto/subtle"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// setupCodeLength 对应部署时随机生成的 16 字节设置码的十六进制长度。
const setupCodeLength = 32

// SetupService 验证私有设置码，是否已使用始终以数据库中的管理员为准。
type SetupService struct {
	accounts *AccountService
	digest   string
}

// NewSetupService 复用登录服务的密码并发限制和管理员创建逻辑。
func NewSetupService(accounts *AccountService, digest string) *SetupService {
	return &SetupService{accounts: accounts, digest: digest}
}

// Required 只返回是否仍需设置，数据库故障不能被视为管理员缺失。
func (s *SetupService) Required(ctx context.Context) (bool, error) {
	exists, err := s.accounts.repository.HasPlatformAdmin(ctx)
	if err != nil {
		return false, err
	}
	return !exists, nil
}

// SetupInput 限定部署者能提交的字段，角色与显示名由服务端指定。
type SetupInput struct {
	Code     string `json:"code"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Initialize 先验证部署者，再检查初始化状态，避免匿名请求触发密码散列。
func (s *SetupService) Initialize(ctx context.Context, input SetupInput) error {
	code := strings.TrimSpace(input.Code)
	digest := auth.TokenDigest(code)
	if len(code) != setupCodeLength || subtle.ConstantTimeCompare([]byte(digest), []byte(s.digest)) != 1 {
		return domain.Problem("FORBIDDEN", "code", "设置码无效，请核对当前沙箱中的文件。")
	}
	created, err := s.accounts.createAdmin(ctx, CreateInput{
		Name:     "Admin",
		Email:    input.Email,
		Password: input.Password,
	})
	if err != nil {
		return err
	}
	if !created {
		return domain.Problem("CONFLICT", "", "管理员已设置，请直接登录。")
	}
	return nil
}
