// 本文件定义运行协调器与单次外部算子调用的边界。
package execution

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// OperatorCall 携带固定版本、完整输入和外发前的权限复核能力。
// Config 和 Snapshot 可能含私有信息，实现只能按外部协议投影获准字段。
type OperatorCall struct {
	RequestID  string
	OperatorID string
	Version    string
	Config     operator.InvocationConfig
	Snapshot   dataset.Snapshot
	Input      dataset.Bundle
	// Recheck 必须在每次真正外发前调用，失败后不得发送。
	Recheck func(context.Context) error
}

// OperatorExecutor 处理一种已登记的算子类型。调用前已持久化派发标记；
// 实现不得自行重发不确定的调用、操作租约或发布结果。
type OperatorExecutor interface {
	// ExecuteOperator 使用固定版本处理完整输入，返回供运行服务校验的数据包；不得自行写回或重发。
	ExecuteOperator(context.Context, OperatorCall) (dataset.Bundle, error)
}

// executor 只使用固定配置对应的实现；重启后若没有该实现，禁止回退到其他服务。
func (s *Service) executor(kind string) (OperatorExecutor, error) {
	executor := s.executors[kind]
	if executor == nil {
		return nil, domain.Problem("NO_ALLOWED_ROUTE", "operator_id", "没有可用的算子调用路径")
	}
	return executor, nil
}
