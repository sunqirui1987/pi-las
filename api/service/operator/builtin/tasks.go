// Package builtin 汇总迁移和网关共用的发布清单，各业务包独立实现算子。
package builtin

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/actiontimeline"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/annotationquality"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/objectrecognition"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/soptimeline"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/privacy"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// release 将业务声明与延迟构造函数配对，迁移不实例化运行时依赖。
type release struct {
	// define 返回算子当前发布的契约。
	define func() operator.TaskDefinition
	// build 仅在网关启动时构造执行器。
	build func() operator.TaskExecutor
}

// releases 将执行依赖绑定到各自的发布项，不向算子传递无关连接。
func releases(model embodiedcaption.VideoInference, resolver modelconnection.VideoResolver, lake *las.Client) []release {
	return []release{
		{
			define: actiontimeline.Definition,
			build: func() operator.TaskExecutor {
				return actiontimeline.NewTask(model, resolver)
			},
		},
		{
			define: annotationquality.Definition,
			build: func() operator.TaskExecutor {
				return annotationquality.NewTask(model, resolver)
			},
		},
		{
			define: objectrecognition.Definition,
			build: func() operator.TaskExecutor {
				return objectrecognition.NewTask(model, resolver)
			},
		},
		{
			define: soptimeline.Definition,
			build: func() operator.TaskExecutor {
				return soptimeline.NewTask(model, resolver)
			},
		},
		{
			define: depth.Definition,
			build: func() operator.TaskExecutor {
				return depth.NewTask(lake)
			},
		},
		{
			define: precheck.Definition,
			build: func() operator.TaskExecutor {
				return precheck.NewTask(lake)
			},
		},
		{
			define: privacy.Definition,
			build: func() operator.TaskExecutor {
				return privacy.NewTask(lake)
			},
		},
	}
}

// Tasks 供网关装配代码声明与一次执行的实现。
func Tasks(model embodiedcaption.VideoInference, resolver modelconnection.VideoResolver, lake *las.Client) []operator.Registration {
	published := releases(model, resolver, lake)
	tasks := make([]operator.Registration, 0, len(published))
	for _, item := range published {
		tasks = append(tasks, operator.Registration{
			Definition:     item.define(),
			Implementation: item.build(),
		})
	}
	return tasks
}

// IDs 校验发布声明并返回迁移需登记的工作台算子 ID。
func IDs() ([]string, error) {
	published := releases(nil, nil, nil)
	definitions := make([]operator.TaskDefinition, 0, len(published))
	for _, item := range published {
		definitions = append(definitions, item.define())
	}
	return operator.PublishedIDs(definitions)
}
