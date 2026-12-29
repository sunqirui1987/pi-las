// Package builtin 集中列出随网关发布的组合工作节点，单步节点由算子契约自动生成。
package builtin

import "github.com/sunqirui1987/pi-las/api/service/worknode"

// Definitions 每次构造独立声明。新组合在同目录定义，并在此登记版本。
func Definitions() []worknode.Definition {
	return []worknode.Definition{
		objectActionsV1(),
	}
}
