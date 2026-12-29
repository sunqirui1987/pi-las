// 本文件为场景执行器绑定输入与输出规则。
package precheck

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// NewTask 绑定本场景的媒体协议、输入校验与成功回执规则。
func NewTask(client *las.Client) operator.TaskExecutor {
	return las.NewTask(client, las.Scenario{
		ID:          ID,
		AllowHTTP:   true,
		Parse:       parseInput,
		ValidResult: validResult,
	})
}
