// Package modeltest 管理管理员确认的真实样本测试及隔离数据集回执。
package modeltest

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Directory 读取精确版本及其独立保存的执行绑定。
type Directory interface {
	// LookupVersion 按共享范围查找精确登记版本的公开声明，用于判断独立测试资格。
	LookupVersion(context.Context, string, string, string) (operator.Version, error)
	// Invocation 读取指定版本及其固定私有调用绑定，不查询其他版本替代。
	Invocation(context.Context, string, string, string) (operator.Version, operator.InvocationConfig, error)
}

// Repository 隔离测试记录和结果修订；状态转换均受持有的租约限制。
type Repository interface {
	// Enqueue 保存已校验的独立测试记录，先持久化再交给后台。
	Enqueue(context.Context, entity.ModelTestRun) error
	// Get 按工作空间、发起管理员、算子版本及测试标识查询隔离记录。
	Get(context.Context, auth.Identity, string, string, string) (entity.ModelTestRun, error)
	// Results 只列出发起管理员可读的最近已提交隔离结果。
	Results(context.Context, auth.Identity, string) ([]entity.ModelTestRun, error)
	// Claim 领取排队或租约已过期的测试，按给定时长分发新租约；无任务时返回空。
	Claim(context.Context, time.Duration) (*entity.ModelTestRun, error)
	// StartCreate 在创建上游会话前持久化派发预约和连接修订。
	StartCreate(context.Context, *entity.ModelTestRun, string) error
	// Bind 持久化原会话标识，恢复后必须沿用此会话。
	Bind(context.Context, *entity.ModelTestRun, string) error
	// StartSend 在证据外发前持久化标记，恢复不能据此自动重发。
	StartSend(context.Context, *entity.ModelTestRun) error
	// SaveMessage 保存上游消息回执，仅按该回执查询对应结果。
	SaveMessage(context.Context, *entity.ModelTestRun, string) error
	// StartWrite 固定终态标签并进入写回阶段，恢复只处理已确认的结果。
	StartWrite(context.Context, *entity.ModelTestRun, string) error
	// Finish 在租约和权限仍有效时提交终态及隔离修订；不能登记共享结果。
	Finish(context.Context, entity.ModelTestRun, *dataset.TestRevision, string) error
}

// Identities 让后台重新检查原管理员的有效身份，不依赖原浏览器会话。
type Identities interface {
	// ResolveWorkspace 根据记录中的操作人和共享范围解析当前身份，调用方再检查管理员角色。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// Upstream 只允许独立会话、一次获准的证据提交及只读事件查询。
type Upstream interface {
	// CreateTest 用固定版本提示词创建独立会话，不借用助手会话。
	CreateTest(context.Context, string) (string, error)
	// SendEvidence 只向该独立会话发送获准的有界 JPEG 证据并返回消息回执。
	SendEvidence(context.Context, string, [][]byte) (string, error)
	// TestEvents 只读查询指定会话与消息的结果；第二个返回值为真时，错误表示确定失败，为假时只能回查。
	TestEvents(context.Context, string, string) (string, bool, error)
}

// Connect 连接固定版本并返回配置修订供恢复核对。
type Connect func(context.Context, operator.InvocationConfig) (Upstream, string, error)

// Service 在请求内只处理授权、输入快照及回执；模型和写回由 worker 完成。
type Service struct {
	directory  Directory
	repository Repository
	identities Identities
	connect    Connect
	data       *dataset.OperatorTestData
}

// NewService 装配模型测试服务，不启动后台或读取外部配置。
func NewService(directory Directory, repository Repository, identities Identities, connect Connect, data *dataset.OperatorTestData) *Service {
	return &Service{
		directory:  directory,
		repository: repository,
		identities: identities,
		connect:    connect,
		data:       data,
	}
}

// Identity 确认当前调用者是具名的共享工作台管理员。
func Identity(ctx context.Context) (auth.Identity, error) {
	identity, err := operator.PlatformIdentity(ctx)
	if err != nil {
		return auth.Identity{}, err
	}
	if identity.ProjectID != domain.WorkspaceID {
		return auth.Identity{}, domain.Problem("FORBIDDEN", "", "当前身份不能访问算子测试")
	}
	return identity, nil
}

// resolve 重新检查记录绑定的原管理员账号状态和工作空间权限。
func (s *Service) resolve(ctx context.Context, run entity.ModelTestRun) (auth.Identity, error) {
	identity, err := s.identities.ResolveWorkspace(ctx, run.CreatedBy, run.Project)
	if err != nil {
		return auth.Identity{}, err
	}
	return Identity(auth.WithIdentity(ctx, identity))
}
