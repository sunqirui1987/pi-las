// 本文件定义业务算子的注册、固定计划和单次执行契约。
package operator

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/contracts"
)

// DatasetOperator 定义可编排的一进一出 LeRobot V3 业务算子。
type DatasetOperator interface {
	// Definition 声明一个不可变版本的端口、参数与运行依赖，构造目录时读取一次。
	Definition() Definition
	// ExecuteOperator 处理完整输入。实现不得自行发布或重发未确认结果的请求。
	ExecuteOperator(context.Context, Call) (dataset.Bundle, error)
}

// Dependency 表示框架必须固定和验证的执行依赖。
type Dependency string

const (
	// NoDependency 表示本地计算无需外部凭证。
	NoDependency Dependency = "none"
	// ModelConnection 表示工作台配置的共享模型连接。
	ModelConnection Dependency = "model_connection"
)

// Definition 分开保存公开元数据与私有运行依赖。
type Definition struct {
	Public     Version
	Dependency Dependency
}

// Call 携带固定版本、完整输入和权限复核能力，不得直接序列化发送给外部服务。
type Call struct {
	Workspace  string
	RequestID  string
	OperatorID string
	Version    string
	Config     InvocationConfig
	Snapshot   dataset.Snapshot
	Input      dataset.Bundle
	// BeforeDispatch 仅供远程算子在每次发送前调用；成功表示权限复核和派发标记已提交。
	BeforeDispatch func(context.Context, *int64) error
	// RecordDiagnostic 保存执行过程中的安全诊断；正式运行不持久化该时间线。
	RecordDiagnostic func(context.Context, Diagnostic) error
}

// InvocationConfig 固定节点参数和模型连接修订，不保存地址和凭证。
type InvocationConfig struct {
	Dependency         Dependency      `json:"dependency"`
	ConnectionRevision string          `json:"connection_revision,omitempty"`
	Parameters         json.RawMessage `json:"parameters"`
}

// VerificationStore 按工作台追踪精确版本在当前依赖修订上的通过状态。
type VerificationStore interface {
	// State 固定需要的连接修订并读取该版本的验证状态；未配置的连接返回空修订。
	State(ctx context.Context, workspace, id, version string, dependency Dependency) (revision string, available bool, err error)
	// CompleteTest 在运行完成事务中验证依赖未变，然后只启用本次版本。
	CompleteTest(ctx context.Context, workspace, id, version, revision string) error
}

// versionKey 区分同一算子的不同发布版本。
type versionKey struct {
	id      string
	version string
}

// registration 固定注册时读取的声明和对应实现。
type registration struct {
	definition     Definition
	implementation DatasetOperator
}

// NewCatalog 按发布顺序装配代码版本，最后注册的同 ID 版本进入广场。
func NewCatalog(verification VerificationStore, implementations ...DatasetOperator) (*Catalog, error) {
	catalog := Builtins()
	if verification == nil && len(implementations) > 0 {
		return nil, fmt.Errorf("业务算子需要验证仓储")
	}
	catalog.verification = verification
	catalog.registered = make(map[versionKey]registration, len(implementations))
	catalog.latest = make(map[string]string, len(implementations))
	for _, implementation := range implementations {
		if implementation == nil {
			return nil, fmt.Errorf("算子实现不能为空")
		}
		definition := implementation.Definition()
		version := definition.Public
		if _, reserved := catalog.versions[version.ID]; reserved || version.ID == "" || version.Version == "" {
			return nil, fmt.Errorf("算子标识或版本无效: %s@%s", version.ID, version.Version)
		}
		key := versionKey{version.ID, version.Version}
		if _, exists := catalog.registered[key]; exists {
			return nil, fmt.Errorf("重复注册算子: %s@%s", version.ID, version.Version)
		}
		if !version.HasDatasetPorts() {
			return nil, fmt.Errorf("算子须声明一对 LeRobot V3 端口: %s@%s", version.ID, version.Version)
		}
		if !validDependency(definition) {
			return nil, fmt.Errorf("算子依赖与外发声明不匹配: %s@%s", version.ID, version.Version)
		}
		if version.Parameters["type"] != "object" {
			return nil, fmt.Errorf("算子参数须声明为 JSON 对象: %s@%s", version.ID, version.Version)
		}
		if _, err := contracts.Compile(version.Parameters); err != nil {
			return nil, fmt.Errorf("算子参数 Schema 无效: %s@%s: %w", version.ID, version.Version, err)
		}
		version.Availability = "UNAVAILABLE"
		version.CallMode = "SYNC"
		version.Protocol = "1"
		version.Preview = "TABLE"
		version.Source = "BUILTIN"
		definition.Public = version
		catalog.registered[key] = registration{definition: definition, implementation: implementation}
		catalog.latest[version.ID] = version.Version
	}
	return catalog, nil
}

// Invocation 固定代码版本的执行依赖；仅由已授权的运行计划调用。
func (c *Catalog) Invocation(ctx context.Context, workspace, id, version string) (Version, InvocationConfig, error) {
	found, err := c.registration(workspace, id, version)
	if err != nil {
		return Version{}, InvocationConfig{}, err
	}
	declaration, revision, err := c.state(ctx, workspace, found.definition)
	if err != nil {
		return Version{}, InvocationConfig{}, err
	}
	if found.definition.Dependency == ModelConnection && revision == "" {
		return Version{}, InvocationConfig{}, modelconnection.Changed()
	}
	return declaration, InvocationConfig{Dependency: found.definition.Dependency, ConnectionRevision: revision}, nil
}

// Executor 只返回固定版本的已注册实现；重启后找不到时不得改用其他版本。
func (c *Catalog) Executor(workspace, id, version string, dependency Dependency) (DatasetOperator, error) {
	found, err := c.registration(workspace, id, version)
	if err != nil || found.definition.Dependency != dependency {
		return nil, domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "没有可用的算子调用路径")
	}
	return found.implementation, nil
}

// CompleteTest 只允许已注册版本用相符的依赖绑定记录独立测试成功。
func (c *Catalog) CompleteTest(ctx context.Context, workspace, id, version string, config InvocationConfig) error {
	found, err := c.registration(workspace, id, version)
	if err != nil {
		return err
	}
	if found.definition.Dependency != config.Dependency || !config.Valid() {
		return modelconnection.Changed()
	}
	return c.verification.CompleteTest(ctx, workspace, id, version, config.ConnectionRevision)
}

// registration 限定共享工作台和精确版本，不公开数据集输入节点的执行入口。
func (c *Catalog) registration(workspace, id, version string) (registration, error) {
	found, exists := c.registered[versionKey{id, version}]
	if workspace != domain.WorkspaceID || !exists {
		return registration{}, domain.Problem("NOT_FOUND", "operator_id", "算子版本不存在")
	}
	return found, nil
}

// validDependency 要求远程版本公开外发范围，本地版本不申请外发权限。
func validDependency(definition Definition) bool {
	switch definition.Dependency {
	case NoDependency:
		return definition.Public.ExternalData == ""
	case ModelConnection:
		return definition.Public.ExternalData != ""
	default:
		return false
	}
}

// Valid 检查持久化计划的依赖标识和修订是否匹配。
func (config InvocationConfig) Valid() bool {
	switch config.Dependency {
	case NoDependency:
		return config.ConnectionRevision == ""
	case ModelConnection:
		return config.ConnectionRevision != ""
	default:
		return false
	}
}
