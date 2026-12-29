// 本文件离线验证工作节点的声明约束、工作台边界和版本锁定。
package worknode

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/helloworld"
)

// greetingDefinition 为版本和输入来源检查准备本地算子组合。
func greetingDefinition(version int) Definition {
	return Definition{
		Ref:  Ref{ID: "greeting_pair", Version: version},
		Name: "组合问候",
		Spec: Spec{
			Parameters: []string{"name"},
			Steps: []Step{
				{OperatorID: "hello_world", Source: "parameter", Field: "name", Output: "first"},
				{OperatorID: "hello_world", Source: "previous", Field: "first", Output: "second"},
			},
		},
	}
}

// TestNodeDefinitions 校验未登记算子、来源冲突和失效定义在启动阶段被拒绝。
func TestNodeDefinitions(t *testing.T) {
	operators := []operator.TaskDefinition{helloworld.Definition()}
	first := greetingDefinition(1)
	if _, err := NewService(nil, operators, first, first); err == nil {
		t.Fatal("重复定义同一版本应被拒绝")
	}
	if _, err := NewService(nil, nil, first); err == nil {
		t.Fatal("缺失算子登记应被拒绝")
	}
	badOutput := greetingDefinition(1)
	badOutput.Spec.Steps[1].Output = "first"
	forward := greetingDefinition(1)
	forward.Spec.Steps[0].Source = "previous"
	forward.Spec.Steps[0].Field = "second"
	missing := greetingDefinition(1)
	missing.Spec.Parameters = nil
	reserved := greetingDefinition(1)
	reserved.ID = "system:greeting"
	for _, def := range []Definition{badOutput, forward, missing, reserved, greetingDefinition(0)} {
		if _, err := NewService(nil, operators, def); err == nil {
			t.Fatal("不合法的工作节点声明不应允许启动")
		}
	}
}

// TestNodeVersionSelection 验证版本不会被读者修改，列表和详情都检查身份。
func TestNodeVersionSelection(t *testing.T) {
	v1 := greetingDefinition(1)
	v2 := greetingDefinition(2)
	service, err := NewService(nil, []operator.TaskDefinition{helloworld.Definition()}, v2, v1)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.Identity{
		Kind:        auth.ConsoleSession,
		WorkspaceID: domain.WorkspaceID,
		Actions:     []string{authz.ManageWorkflow},
	}
	ctx := auth.WithIdentity(t.Context(), actor)
	list, err := service.List(ctx)
	if err != nil || len(list) != 2 || list[1].Ref != v2.Ref {
		t.Fatal("单步节点和最新组合版本各出现一次")
	}
	current, err := service.Get(ctx, Ref{ID: v1.ID})
	if err != nil || current.Ref != v2.Ref {
		t.Fatal("省略版本应读取最新版")
	}
	current.Spec.Steps[0].Field = "changed"
	v2.Spec.Parameters[0] = "changed"
	for _, ref := range []Ref{v1.Ref, v2.Ref} {
		item, err := service.Get(ctx, ref)
		if err != nil || item.Ref != ref || item.Spec.Steps[0].Field != "name" || item.Spec.Parameters[0] != "name" {
			t.Fatal("精确版本不能受调用方更改影响")
		}
	}
	if _, err := service.Get(ctx, Ref{ID: v1.ID, Version: 3}); err == nil {
		t.Fatal("未登记版本不能退回最新版")
	}
	actor.WorkspaceID = "other"
	if _, err := service.List(auth.WithIdentity(t.Context(), actor)); err == nil {
		t.Fatal("跨工作台读取列表应被拒绝")
	}
	if _, err := service.Get(t.Context(), v1.Ref); err == nil {
		t.Fatal("未登录读取定义应被拒绝")
	}
}

// TestNodeExampleOutputs 示例必须能走通执行时的输出投影，不接受错误的输出键和数组形状。
func TestNodeExampleOutputs(t *testing.T) {
	badKey := helloworld.Definition()
	badKey.EpisodeMapping.Output = "bad key"
	badArray := helloworld.Definition()
	badArray.ExampleOutput = []byte(`[]`)
	for _, def := range []operator.TaskDefinition{badKey, badArray} {
		if _, err := NewService(nil, []operator.TaskDefinition{def}); err == nil {
			t.Fatal("无效结果声明不应生成工作节点")
		}
	}
}
