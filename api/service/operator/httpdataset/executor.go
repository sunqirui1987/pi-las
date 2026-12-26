// 本文件把正式运行的业务输入投影为普通 HTTPS 算子协议。
package httpdataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
)

// ExecuteOperator 只发送固定版本与本次输入；不向外部服务发送快照存储位置。
func (c *Client) ExecuteOperator(ctx context.Context, call execution.OperatorCall) (dataset.Bundle, error) {
	request := Invocation{
		RequestID:       call.RequestID,
		OperatorID:      call.OperatorID,
		OperatorVersion: call.Version,
		Input:           NewInputDataset(call.Snapshot, call.Input),
	}
	if err := call.Recheck(ctx); err != nil {
		return dataset.Bundle{}, err
	}
	return c.Execute(ctx, call.Config.BaseURL, request)
}
