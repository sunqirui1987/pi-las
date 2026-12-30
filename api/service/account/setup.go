// 本文件限定由实例所有者发起的首次管理员迁移，不允许重置或覆盖已有账号。
package account

import (
	"context"
	"crypto/subtle"
	"strings"
	"sync"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// setupCodeLength 对应部署时随机生成的 16 字节设置码的十六进制长度。
const setupCodeLength = 32

// AdminMigration 仅接受已校验的首位管理员资料，迁移程序和数据库由部署端指定。
type AdminMigration func(context.Context, CreateInput) error

// SetupService 验证私有设置码，是否已使用始终以数据库中的管理员为准。
type SetupService struct {
	repository Repository
	digest     string
	migrate    AdminMigration
	running    sync.Mutex
}

// NewSetupService 装配显式启用的首次设置，不在启动阶段创建账号。
func NewSetupService(repository Repository, digest string, migrate AdminMigration) *SetupService {
	return &SetupService{repository: repository, digest: digest, migrate: migrate}
}

// Required 只返回是否仍需设置，数据库故障不能被视为管理员缺失。
func (s *SetupService) Required(ctx context.Context) (bool, error) {
	exists, err := s.repository.HasPlatformAdmin(ctx)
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

// Initialize 先验证部署者，再检查初始化状态，避免匿名请求触发迁移或密码散列。
func (s *SetupService) Initialize(ctx context.Context, input SetupInput) error {
	code := strings.TrimSpace(input.Code)
	digest := auth.TokenDigest(code)
	if len(code) != setupCodeLength || subtle.ConstantTimeCompare([]byte(digest), []byte(s.digest)) != 1 {
		return domain.Problem("FORBIDDEN", "code", "设置码无效，请核对当前沙箱中的文件。")
	}
	// 单实例只启动一个迁移子进程，最终并发冲突仍由数据库管理员唯一索引裁决。
	if !s.running.TryLock() {
		return domain.Problem("LOGIN_BUSY", "", "管理员设置正在进行，请稍后刷新。")
	}
	defer s.running.Unlock()
	required, err := s.Required(ctx)
	if err != nil {
		return err
	}
	if !required {
		return domain.Problem("CONFLICT", "", "管理员已设置，请直接登录。")
	}
	user := CreateInput{Name: "Admin", Email: input.Email, Password: input.Password}
	if _, _, err := validateUser(user); err != nil {
		return err
	}
	if strings.TrimSpace(user.Password) == "" {
		return domain.Problem("INVALID_INPUT", "password", "密码不能全为空白字符")
	}
	return s.migrate(ctx, user)
}
