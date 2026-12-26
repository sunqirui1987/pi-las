// 本文件声明后台登记的版本，以及连接设置与画布参数的公开边界。
package operator

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/account"
)

const (
	// APIKind 标记普通 HTTP 服务登记。
	APIKind = "HTTP"
	// APICategory 标记普通 API 的公开分类。
	APICategory = "普通 API"
)

// Registration 描述后台一次登记的不可变声明；私有配置不进入目录。
type Registration struct {
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
}

// InvocationConfig 保存版本私有服务地址或AI智能体绑定。
type InvocationConfig struct {
	Kind          string `json:"kind"`
	BaseURL       string `json:"base_url,omitempty"`
	ModelID       string `json:"model_id,omitempty"`
	Prompt        string `json:"prompt,omitempty"`
	AgentID       string `json:"agent_id,omitempty"`
	AgentVersion  int    `json:"agent_version,omitempty"`
	EnvironmentID string `json:"environment_id,omitempty"`
}

// RegistrationRepository 原子维护公开声明、私有配置和版本生命周期。
type RegistrationRepository interface {
	// RegisterVersion 原子写入公开声明和私有调用配置，初始版本保持不可执行。
	RegisterVersion(context.Context, string, string, Version, InvocationConfig) error
	// ProjectVersions 查询该范围内公开登记声明，可选择全部版本或每个算子的最新版本。
	ProjectVersions(context.Context, string, bool) ([]Version, error)
	// Invocation 读取后台指定版本的声明及绑定，调用方只投影编辑所需字段。
	Invocation(context.Context, string, string, string) (Version, InvocationConfig, error)
	// EditAPIVersion 保存名称或地址变更，基准检查和版本写入在同一事务内完成。
	EditAPIVersion(context.Context, string, string, string, string, Registration) (Version, error)
	// DeleteOperator 在确认基准版本与引用后撤下登记，保留历史记录。
	DeleteOperator(context.Context, string, string, string) error
	// ReserveAgentVersion 分配登记标识，或读取同一登记请求的可恢复检查点。
	ReserveAgentVersion(context.Context, AgentRegistration) (AgentReservation, error)
	// SaveAgentReceipt 持久化已创建的 Agent 回执，环境阶段只能在此后领取。
	SaveAgentReceipt(context.Context, AgentRegistration, AgentReceipt) error
	// DispatchEnvironment 原子记录环境派发，避免并发创建多个环境。
	DispatchEnvironment(context.Context, AgentRegistration) error
	// AllowEnvironmentRetry 只在上游明确拒绝创建时释放环境派发标记，保留原 Agent 回执。
	AllowEnvironmentRetry(context.Context, AgentRegistration) error
	// FinishAgentVersion 将最终回执与固定的公开及私有版本原子提交。
	FinishAgentVersion(context.Context, AgentRegistration, Version, InvocationConfig) error
	// ReleaseAgentVersion 只释放未产生远端 Agent 副作用的预约，不回收已创建的资源。
	ReleaseAgentVersion(context.Context, AgentRegistration) error
}

// Registry 管理后台登记；结构校验不代替真实服务验证。
type Registry struct {
	repository RegistrationRepository
	probe      *http.Client
	agents     AgentProvisioner
}

// NewRegistry 注入登记仓储并构造隔离的连接测试客户端。
func NewRegistry(repository RegistrationRepository, agents AgentProvisioner) *Registry {
	return &Registry{repository: repository, probe: newProbeClient(), agents: agents}
}

// List 仅列后台登记的公开声明，不返回私有调用配置。
func (s *Registry) List(ctx context.Context) ([]Version, error) {
	if _, err := PlatformIdentity(ctx); err != nil {
		return nil, err
	}
	return s.repository.ProjectVersions(ctx, domain.WorkspaceID, false)
}

// PlatformIdentity 确认是平台管理员会话；普通账号和客户令牌不能登记版本。
func PlatformIdentity(ctx context.Context) (auth.Identity, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok || identity.Kind != auth.ConsoleSession || identity.Role != account.PlatformAdmin || identity.Subject == "" {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "仅平台管理员可管理算子")
	}
	return identity, nil
}

// Register 保存共享声明；没有受支持的执行路径时不开放编排。
func (s *Registry) Register(ctx context.Context, input Registration) (Version, error) {
	identity, err := PlatformIdentity(ctx)
	if err != nil {
		return Version{}, err
	}
	endpoint, err := parseBaseURL(input.BaseURL)
	if err != nil {
		return Version{}, err
	}
	version, err := input.declaration(domain.ID("api_"))
	if err != nil {
		return Version{}, err
	}
	config := InvocationConfig{Kind: APIKind, BaseURL: endpoint.String()}
	if err := s.repository.RegisterVersion(ctx, domain.WorkspaceID, identity.Subject, version, config); err != nil {
		return Version{}, err
	}
	return version, nil
}

// declaration 校验表单并显式组装公开元数据，私有配置不会被投影。
func (input Registration) declaration(id string) (Version, error) {
	name := strings.TrimSpace(input.Name)
	if !validOperatorName(name) {
		return Version{}, domain.Problem("INVALID_INPUT", "name", "请填写有效的算子名称")
	}
	return Version{
		ID: id, Version: "1", Name: name,
		Inputs:       map[string]Port{"input": DatasetPort()},
		Outputs:      map[string]Port{"output": DatasetPort()},
		Parameters:   map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Availability: "UNAVAILABLE", CallMode: "SYNC", Protocol: "1", Preview: "TABLE", Source: "PLATFORM", Category: APICategory,
	}, nil
}

// validOperatorName 拒绝空白名称和控制字符，长度按字节限制。
func validOperatorName(name string) bool {
	return name != "" && len(name) <= 160 && !strings.ContainsFunc(name, unicode.IsControl)
}
