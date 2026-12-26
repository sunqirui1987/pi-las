// 本文件登记AI智能体算子配置，不启动 Session 或执行模型。
package operator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// ManagedAgentKind 标记七牛 Agent 绑定，不允许直连模型。
const ManagedAgentKind = "MANAGED_AGENT"

// ManagedAgentCategory 是公开目录的大模型算子分类。
const ManagedAgentCategory = "大模型"

// ManagedRegistration 是模型算子登记的全部用户输入。
type ManagedRegistration struct {
	Name    string `json:"name"`
	ModelID string `json:"model_id"`
	Prompt  string `json:"prompt"`
}

// AgentRegistration 记录远端创建的重放身份，不保存提示词或密钥。
type AgentRegistration struct {
	Project, Author, Key, Digest string
	OperatorID, BaseVersion string
	Settings ManagedRegistration
}

// AgentReservation 返回标识和可继续的 Agent 回执，或已结算版本。
type AgentReservation struct {
	OperatorID string
	Version string
	Agent      *AgentReceipt
	Completed  *Version
}

// AgentReceipt 固定已验证的 Agent 版本、区域和模型，供环境断点恢复。
type AgentReceipt struct {
	ID, BaseURL, ModelID string
	Version              int
}

// AgentConnection 把一次平台配置快照与仅能创建配置的客户端绑定。
type AgentConnection struct {
	BaseURL           string
	CreateAgent       func(context.Context, string, string, string) (string, int, error)
	CreateEnvironment func(context.Context, string) (string, error)
}

// AgentProvisioner 只负责目录查询和配置创建，不提供 Session 方法。
type AgentProvisioner interface {
	// Models 查询可用于登记的模型标识，不创建智能体或会话。
	Models(context.Context) ([]string, error)
	// Connect 固定当前平台连接，返回限定为创建 Agent 和环境的能力，调用此方法不提交创建请求。
	Connect(context.Context) (AgentConnection, error)
}

// ErrProvisionRejected 表示上游明确拒绝写入，可以安全继续同一登记。
var ErrProvisionRejected = errors.New("七牛明确拒绝了创建请求")

// ManagedModels 只让管理员读取可选模型标识。
func (s *Registry) ManagedModels(ctx context.Context) ([]string, error) {
	if _, err := PlatformIdentity(ctx); err != nil {
		return nil, err
	}
	return s.agents.Models(ctx)
}

// RegisterManaged 只在预约成功后创建远端配置；重复请求不得重复创建。
func (s *Registry) RegisterManaged(ctx context.Context, input ManagedRegistration, key string) (Version, error) {
	return s.registerManaged(ctx, "", "", input, key)
}

// registerManaged 复用初始登记和编辑的校验、预约与外部派发。
func (s *Registry) registerManaged(ctx context.Context, id, base string, input ManagedRegistration, key string) (Version, error) {
	identity, err := PlatformIdentity(ctx)
	if err != nil {
		return Version{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.ModelID = strings.TrimSpace(input.ModelID)
	input.Prompt = strings.TrimSpace(input.Prompt)
	if !validOperatorName(input.Name) {
		return Version{}, domain.Problem("INVALID_INPUT", "name", "请填写有效的算子名称")
	}
	if !ValidManagedModel(input.ModelID) {
		return Version{}, domain.Problem("INVALID_INPUT", "model_id", "请选择有效的 Modelink 模型")
	}
	if input.Prompt == "" || len(input.Prompt) > 16000 || strings.ContainsFunc(input.Prompt, unsafePromptCharacter) {
		return Version{}, domain.Problem("INVALID_INPUT", "prompt", "请输入不超过 16000 字节的任务提示词")
	}
	encoded, err := json.Marshal([]any{id, base, input})
	if err != nil {
		return Version{}, err
	}
	digest := sha256.Sum256(encoded)
	request := AgentRegistration{
		Project: domain.WorkspaceID, Author: identity.Subject, Key: key, Digest: hex.EncodeToString(digest[:]),
		OperatorID: id, BaseVersion: base, Settings: input,
	}
	reservation, err := s.repository.ReserveAgentVersion(ctx, request)
	if err != nil {
		return Version{}, err
	}
	if reservation.Completed != nil {
		return *reservation.Completed, nil
	}
	return s.provision(ctx, request, reservation, input)
}

// provision 完成未确认的阶段，成功回执在客户端断开后仍会写入。
func (s *Registry) provision(ctx context.Context, request AgentRegistration, reservation AgentReservation, input ManagedRegistration) (Version, error) {
	connection, err := s.agents.Connect(ctx)
	if err != nil {
		if reservation.Agent == nil {
			return Version{}, s.releaseProvisionPhase(ctx, request, false, err)
		}
		return Version{}, err
	}
	if reservation.Agent != nil && reservation.Agent.BaseURL != connection.BaseURL {
		return Version{}, domain.Problem("CONFLICT", "base_url", "请先恢复原登记的七牛区域，再重试环境创建")
	}
	if err := ctx.Err(); err != nil {
		if reservation.Agent == nil {
			return Version{}, s.releaseProvisionPhase(ctx, request, false, err)
		}
		return Version{}, err
	}
	receipt := reservation.Agent
	if receipt == nil {
		receipt, err = s.createAgent(ctx, request, input, connection)
		if err != nil {
			return Version{}, err
		}
	}
	return s.createEnvironment(ctx, request, reservation, input, connection, *receipt)
}

// createAgent 在环境派发前保存已验证的 Agent 回执。
func (s *Registry) createAgent(ctx context.Context, request AgentRegistration, input ManagedRegistration, connection AgentConnection) (*AgentReceipt, error) {
	// 仅在新建 Agent 前核对目录，续办和重放不受最新目录影响。
	models, err := s.agents.Models(ctx)
	if err != nil {
		return nil, s.releaseProvisionPhase(ctx, request, false, err)
	}
	if !slices.Contains(models, input.ModelID) {
		err := domain.Problem("INVALID_INPUT", "model_id", "所选模型已不可用，请重新选择")
		return nil, s.releaseProvisionPhase(ctx, request, false, err)
	}
	id, version, err := connection.CreateAgent(ctx, input.Name, input.ModelID, input.Prompt)
	if errors.Is(err, ErrProvisionRejected) {
		problem := domain.Problem("INVALID_INPUT", "managed_agents", "七牛拒绝创建智能体，请检查区域、AGENTAPI_API_KEY 和所选模型")
		return nil, s.releaseProvisionPhase(ctx, request, false, problem)
	}
	if err != nil {
		return nil, AgentCreationUnknown()
	}
	receipt := AgentReceipt{ID: id, BaseURL: connection.BaseURL, ModelID: input.ModelID, Version: version}
	resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repository.SaveAgentReceipt(resultCtx, request, receipt); err != nil {
		return nil, AgentCreationUnknown()
	}
	return &receipt, nil
}

// createEnvironment 原子结算环境和版本；只能在确认未写时继续环境阶段。
func (s *Registry) createEnvironment(ctx context.Context, request AgentRegistration, reservation AgentReservation, input ManagedRegistration, connection AgentConnection, receipt AgentReceipt) (Version, error) {
	if err := ctx.Err(); err != nil {
		return Version{}, err
	}
	if err := s.repository.DispatchEnvironment(ctx, request); err != nil {
		return Version{}, err
	}
	environmentID, err := connection.CreateEnvironment(ctx, reservation.OperatorID)
	if errors.Is(err, ErrProvisionRejected) {
		problem := domain.Problem("INVALID_INPUT", "environment", "七牛拒绝创建云环境；检查配置后在本弹窗重试，不会重复创建 Agent")
		return Version{}, s.releaseProvisionPhase(ctx, request, true, problem)
	}
	if err != nil {
		return Version{}, AgentCreationUnknown()
	}
	declaration := Registration{Name: input.Name}
	version, err := declaration.declaration(reservation.OperatorID)
	if err != nil {
		return Version{}, AgentCreationUnknown()
	}
	version.Category = ManagedAgentCategory
	version.Version = reservation.Version
	private := InvocationConfig{
		Kind: ManagedAgentKind, BaseURL: receipt.BaseURL, ModelID: receipt.ModelID,
		Prompt: input.Prompt, AgentID: receipt.ID, AgentVersion: receipt.Version, EnvironmentID: environmentID,
	}
	resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repository.FinishAgentVersion(resultCtx, request, version, private); err != nil {
		return Version{}, AgentCreationUnknown()
	}
	return version, nil
}

// releaseProvisionPhase 只释放明确未外发或被拒绝的阶段。
func (s *Registry) releaseProvisionPhase(ctx context.Context, request AgentRegistration, environment bool, reason error) error {
	resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	release := s.repository.ReleaseAgentVersion
	if environment {
		release = s.repository.AllowEnvironmentRetry
	}
	if err := release(resultCtx, request); err != nil {
		return AgentCreationUnknown()
	}
	return reason
}

// AgentCreationUnknown 阻止从未决或不确定的创建操作触发重复外发。
func AgentCreationUnknown() error {
	return domain.Problem("AGENT_CREATION_UNKNOWN", "managed_agents", "智能体或云环境仍在登记，或结果无法确认；请核对七牛控制台，不要重复创建")
}

// managedModelID 允许 Modelink 的供应方前缀及模型名，不允许空白或 URL 参数。
var managedModelID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.:/-]{0,255}$")

// ValidManagedModel 校验 Modelink 模型标识的格式。
func ValidManagedModel(id string) bool {
	return managedModelID.MatchString(id)
}

// unsafePromptCharacter 允许常规多行文本，但拒绝其他控制字符。
func unsafePromptCharacter(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
}
