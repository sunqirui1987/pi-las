// Package builtin 汇总迁移和网关共用的发布清单，各业务包独立实现算子。
package builtin

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/actiontimeline"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/objectrecognition"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/soptimeline"
	"github.com/sunqirui1987/pi-las/api/service/operator/helloworld"
)

// release 将业务声明和构造函数配对，迁移只使用声明。
type release struct {
	// define 返回算子当前发布的契约。
	define func() operator.TaskDefinition
	// build 使用运行时依赖构造算子实现。
	build func(embodiedcaption.VideoInference, embodiedcaption.VideoResolver) operator.TaskExecutor
}

// releases 是迁移与网关共用的静态发布清单。
func releases() []release {
	return []release{
		{define: helloworld.Definition, build: localGreeting},
		{define: objectrecognition.Definition, build: objectrecognition.NewTask},
		{define: actiontimeline.Definition, build: actiontimeline.NewTask},
		{define: soptimeline.Definition, build: soptimeline.NewTask},
	}
}

// localGreeting 构造无需视频依赖的本地算子。
func localGreeting(embodiedcaption.VideoInference, embodiedcaption.VideoResolver) operator.TaskExecutor {
	return helloworld.NewTask()
}

// Tasks 供网关装配代码声明与一次执行的实现。
func Tasks(model embodiedcaption.VideoInference, resolver embodiedcaption.VideoResolver) []operator.Registration {
	published := releases()
	tasks := make([]operator.Registration, 0, len(published))
	for _, item := range published {
		tasks = append(tasks, operator.Registration{
			Definition:     item.define(),
			Implementation: item.build(model, resolver),
		})
	}
	return tasks
}

// IDs 校验发布声明并返回迁移需登记的工作台算子 ID。
func IDs() ([]string, error) {
	published := releases()
	definitions := make([]operator.TaskDefinition, 0, len(published))
	for _, item := range published {
		definitions = append(definitions, item.define())
	}
	return operator.PublishedIDs(definitions)
}
