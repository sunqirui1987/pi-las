// Package builtin 集中列出随网关发布的组合工作节点，单步节点由算子契约自动生成。
package builtin

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// Definitions 每次构造独立声明。新组合在同目录定义，并在此登记版本。
func Definitions() []worknode.Definition {
	return []worknode.Definition{
		objectActionsV2(),
	}
}

// CheckRelease 在迁移前复用网关的纯契约、示例、节点和组合校验，不访问运行时连接。
func CheckRelease(entries []operator.Registration) ([]string, error) {
	if _, err := operator.NewTaskCatalog(nil, entries...); err != nil {
		return nil, err
	}
	defs := make([]operator.TaskDefinition, 0, len(entries))
	for _, entry := range entries {
		defs = append(defs, entry.Definition)
	}
	if _, err := worknode.NewService(nil, defs, Definitions()...); err != nil {
		return nil, err
	}
	return operator.PublishedIDs(defs)
}
