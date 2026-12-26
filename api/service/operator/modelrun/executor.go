// 本文件为正式运行使用的模型执行端口装配冻结数据包的证据读取。
package modelrun

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
)

// Executor 将正式运行固定的整包输入转为只读 Episode 证据，不读取原目录。
type Executor struct {
	connect modeltest.Connect
}

// NewExecutor 注入服务端连接，不创建会话、不解析录制。
func NewExecutor(connect modeltest.Connect) *Executor {
	return &Executor{connect: connect}
}

// ExecuteOperator 为当前固定快照创建证据读取器，并逐次复核外发权限。
func (e *Executor) ExecuteOperator(ctx context.Context, call execution.OperatorCall) (dataset.Bundle, error) {
	reader, err := dataset.NewBundleEvidenceReader(ctx, call.Snapshot, call.Input)
	if err != nil {
		return dataset.Bundle{}, err
	}
	return NewRunner(e.connect, reader).ExecuteChecked(ctx, call.Config, call.Snapshot, call.Input, call.Recheck)
}
