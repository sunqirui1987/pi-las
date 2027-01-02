// Package account 管理账号及控制台会话，不处理客户 API 令牌。
package account

import (
	"context"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

const (
	// PlatformAdmin 是可维护平台设置的账号角色。
	PlatformAdmin = "platform_admin"
	// Member 是由管理员创建的工作台成员。
	Member = "user"
)

// SessionLifetime 是登录会话的绝对有效期。
const SessionLifetime = 12 * time.Hour

// ErrMissing 表示账号或会话不存在，不包含查询条件。
var ErrMissing = errors.New("账号或会话不存在")

// Repository 持久化账号及会话，覆盖发放、停用与撤销的事务边界。
type Repository interface {
	// InsertPlatformAdmin 在事务内复核首位管理员，已初始化时保留原账号。
	InsertPlatformAdmin(context.Context, *entity.User) error
	// HasPlatformAdmin 检查平台管理员是否已初始化，不读取账号资料。
	HasPlatformAdmin(context.Context) (bool, error)
	// UserByEmail 按邮箱读取登录所需的账号状态和密码摘要。
	UserByEmail(context.Context, string) (entity.User, error)
	// IssueSession 仅在账号仍启用且密码摘要未变时发放会话。
	IssueSession(ctx context.Context, userID string, verifiedHash []byte, digest string, expiresAt time.Time) error
	// SessionUser 按摘要读取当前未过期会话的启用账号，不返回密码摘要。
	SessionUser(context.Context, string, time.Time) (entity.User, error)
	// RevokeSession 只撤销匹配摘要的会话，其他登录继续有效。
	RevokeSession(context.Context, string) error
	// ListUsers 读取平台成员管理所需的非凭证资料。
	ListUsers(context.Context) ([]entity.User, error)
	// SetUserDisabled 只修改普通账号；停用时在同一次更新中清除会话。
	SetUserDisabled(context.Context, string, bool) error
	// UserByID 按标识读取公开账号资料及启停状态，供后台重新授权。
	UserByID(context.Context, string) (entity.User, error)
	// InsertUser 插入指定角色的账号，邮箱冲突时保留已有账号。
	InsertUser(context.Context, *entity.User) error
	// SessionPasswordHash 仅为本人改密读取匹配会话的账号密码摘要。
	SessionPasswordHash(ctx context.Context, userID, digest string) ([]byte, error)
	// ChangePassword 要求本人会话仍然有效，更新密码时同步撤销会话。
	ChangePassword(ctx context.Context, userID, digest string, hash []byte) error
	// ResetMemberPassword 只修改普通成员的密码并清除该成员的会话。
	ResetMemberPassword(ctx context.Context, userID string, hash []byte) error
}

// Profile 是浏览器可见的账号信息，不包含密码或会话摘要。
type Profile struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	Disabled  bool      `json:"disabled"`
	CreatedAt time.Time `json:"created_at"`
}

// AccountService 通过仓储查询控制台身份并控制登录散列的并发量。
type AccountService struct {
	repository    Repository
	passwordSlots chan struct{}
	signer        *auth.JWT
}

// NewAccountService 装配账号服务，不创建默认用户。
func NewAccountService(repository Repository) *AccountService {
	const parallelPasswordChecks = 4
	return &AccountService{
		repository:    repository,
		passwordSlots: make(chan struct{}, parallelPasswordChecks),
	}
}

// NewLoginService 仅由网关注入实例密钥，普通导入和配置命令不签发凭证。
func NewLoginService(repository Repository, root [32]byte) *AccountService {
	service := NewAccountService(repository)
	service.signer = auth.NewJWT(root, auth.ConsoleAudience)
	return service
}

// profile 投影公开字段，避免直接把数据库记录交给 Handler。
func profile(user entity.User) Profile {
	return Profile{
		ID: user.ID, Email: user.Email, Name: user.Name,
		Role: user.Role, Disabled: user.Disabled, CreatedAt: user.CreatedAt,
	}
}
