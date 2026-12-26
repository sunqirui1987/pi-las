package assistant

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// Scope 仅从认证上下文和已检查的工作流构造。
type Scope struct{ Project, User, Workflow string }

// TurnInput 绑定一条幂等消息与其草稿快照。
type TurnInput struct {
	MessageID      string   `json:"client_message_id"`
	ConversationID string   `json:"conversation_id"`
	Text           string   `json:"text"`
	Revision       int      `json:"base_revision"`
	Selection      []string `json:"selection"`
}

// TurnRef 用于本地 SSE 和同一对话的后续轮次。
type TurnRef struct {
	ID             string `json:"turn_id"`
	ConversationID string `json:"conversation_id"`
}

// Event 是经过筛选的本地事件；候选只显示修改摘要。
type Event struct {
	Kind        string `json:"kind"`
	Text        string `json:"text,omitempty"`
	CandidateID string `json:"candidate_id,omitempty"`
	Revision    int    `json:"base_revision,omitempty"`
}

// Turn 是持久化的一轮及其安全事件缓冲区。
type Turn struct {
	NewConversation bool
	TurnRef
	Scope    Scope
	Digest   string
	Revision int
	Deadline time.Time
	State    string
	Events   []Event
}

// Conversation 保存固定连接下的上游 ID 与最近确认的序号。
type Conversation struct {
	Upstream string
	Sequence int64
	Revision string
}

// Candidate 是待确认的图，不能由上游直接应用。
type Candidate struct {
	ID       string
	Revision int
	State    string
	Graph    workflow.Graph
	Result   workflow.Draft
}

const (
	// Running 表示已经接受一轮，尚未写入终态。
	Running = "running"
	// Done 表示上游明确完成当前轮次。
	Done = "done"
	// Failed 表示不应重发或继续旧上游会话。
	Failed = "failed"
	// Stopped 表示用户已请求中断。
	Stopped = "stopped"
	// Preview 表示尚未确认的修改。
	Preview = "preview"
	// Applied 表示已提交同一草稿修订。
	Applied = "applied"
	// Dismissed 表示用户拒绝候选。
	Dismissed = "dismissed"
)

// Repository 定义共享数据库上的轮次与候选原子操作。
type Repository interface {
	// Begin 按对话串行受理新轮次；相同消息可复用原回执，布尔值表示是否新受理。
	Begin(context.Context, Turn, string) (TurnRef, Conversation, bool, error)
	// Turn 在同一工作流和操作人范围内读取轮次，不暴露他人对话。
	Turn(context.Context, Scope, string) (Turn, error)
	// Bind 只为仍活跃的轮次保存上游会话标识，停止后不允许绑定。
	Bind(context.Context, Turn, string) error
	// Append 为活跃轮次原子写入安全事件及其可选候选。
	Append(context.Context, Turn, Event, *Candidate) error
	// Finish 原子结束轮次、附加终态事件并更新会话，事件序号用于维护顺序。
	Finish(context.Context, Turn, string, int64, Event) (Conversation, error)
	// Candidate 锁定当前操作人的候选并保存回调结果；回调只做本地业务写入。
	Candidate(context.Context, Scope, string, func(context.Context, Candidate) (Candidate, error)) (Candidate, error)
}

// Catalog 限制助手只使用可编排节点的公开定义。
type Catalog interface {
	// workflow.Catalog 提供候选图校验所需的固定算子版本解析。
	workflow.Catalog
	// WorkflowNodes 列出内置节点及当前授权范围内已登记的业务版本，支持名称与分类筛选，不返回私有调用配置。
	WorkflowNodes(context.Context, string, string) ([]operator.Version, error)
}

// UpstreamFactory 由入口装配实际AI智能体客户端，测试可显式换用模拟传输。
type UpstreamFactory func(Connection) *managedagents.Client

// WorkspaceResolver 重新核对后台工具调用时的账号状态和资源归属。
type WorkspaceResolver interface {
	// ResolveWorkspace 按原操作人和范围重新检查当前成员身份，拒绝已停用账号。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// WorkflowDrafts 允许读取草稿，并在用户确认时按预期修订保存；不提供发布和执行。
type WorkflowDrafts interface {
	// Draft 读取当前授权工作流已确认的草稿及其修订。
	Draft(context.Context, string) (workflow.Draft, error)
	// SaveDraft 按预期修订保存候选图；修订冲突时不得覆盖用户已有编辑。
	SaveDraft(context.Context, string, int, workflow.Graph) (workflow.Draft, error)
}

// Service 校验请求与草稿，管理助手轮次；不运行算子。
type Service struct {
	settings   SettingsRepository
	repository Repository
	workflows  WorkflowDrafts
	catalog    Catalog
	workspace  WorkspaceResolver
	upstream   UpstreamFactory
	lifecycle  context.Context
	slots      chan struct{}
	workers    sync.WaitGroup
	gate       sync.Mutex
	closing    bool
	active     map[string]context.CancelFunc
}

// NewService 使用服务生命周期管理后台订阅，不在构造时启动任务。
func NewService(lifecycle context.Context, settings SettingsRepository, repository Repository, workflows WorkflowDrafts, catalog Catalog, workspace WorkspaceResolver, upstream UpstreamFactory) *Service {
	return &Service{
		settings: settings, repository: repository, workflows: workflows, catalog: catalog,
		workspace: workspace, upstream: upstream, lifecycle: lifecycle,
		slots: make(chan struct{}, 12), active: make(map[string]context.CancelFunc),
	}
}

// registerTurn 保存本进程请求的取消函数；数据库仍是轮次状态的唯一依据。
func (s *Service) registerTurn(turn Turn, cancel context.CancelFunc) {
	s.gate.Lock()
	defer s.gate.Unlock()
	s.active[turn.ID] = cancel
}

// cancelTurn 停止本进程的外部请求；其他实例依靠数据库的活跃轮次检查。
func (s *Service) cancelTurn(turn Turn) {
	s.gate.Lock()
	defer s.gate.Unlock()
	if cancel := s.active[turn.ID]; cancel != nil {
		cancel()
		delete(s.active, turn.ID)
	}
}

// Status 仅向已获准读取该工作流的成员报告可用性。
func (s *Service) Status(ctx context.Context, id string) (bool, error) {
	if _, err := s.workflows.Draft(ctx, id); err != nil {
		return false, err
	}
	settings, err := s.settings.Settings(ctx)
	return settings.Ready, err
}

// editScope 拒绝客户令牌，项目与用户范围不接受模型或浏览器指定。
func editScope(ctx context.Context, id string) (Scope, error) {
	user, err := authz.Require(ctx, authz.EditWorkflow)
	if err != nil {
		return Scope{}, err
	}
	if user.Kind != auth.ConsoleSession {
		return Scope{}, domain.Problem("FORBIDDEN", "", "仅登录的项目成员可操作助手")
	}
	return Scope{Project: user.ProjectID, Workflow: id, User: user.Subject}, nil
}

// reserve 在关闭之前登记后台责任，事务失败时仍由调用方释放名额。
func (s *Service) reserve() error {
	s.gate.Lock()
	defer s.gate.Unlock()
	if s.closing || s.lifecycle.Err() != nil || s.upstream == nil {
		return Unavailable()
	}
	select {
	case s.slots <- struct{}{}:
		s.workers.Add(1)
		return nil
	default:
		return domain.Problem("ASSISTANT_BUSY", "", "画布助手正忙，请稍后重试")
	}
}

// release 释放接受阶段保留的名额，允许服务结束。
func (s *Service) release() {
	<-s.slots
	s.workers.Done()
}

// Wait 停止接受新轮次并等待已取消后台任务保存本地终态。
func (s *Service) Wait() error {
	s.gate.Lock()
	s.closing = true
	s.gate.Unlock()
	completed := make(chan struct{})
	go func() {
		s.workers.Wait()
		close(completed)
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-completed:
		return nil
	case <-timer.C:
		return errors.New("等待助手轮次退出超时")
	}
}
