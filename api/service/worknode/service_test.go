// 本文件离线验证工作节点的声明约束、工作台边界和版本锁定。
package worknode

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/testutil/greeting"
)

// TestNodeVersionSelection 只读目录与算子发布版本一致，不能通过旧版本号或未授权身份获取。
func TestNodeVersionSelection(t *testing.T) {
	def := greeting.Definition()
	if _, err := NewService(nil, []operator.TaskDefinition{def, def}); err == nil {
		t.Fatal("重复算子应被拒绝")
	}
	hidden := def
	hidden.Workflow = nil
	service, err := NewService(nil, []operator.TaskDefinition{def, hidden})
	if err != nil {
		t.Fatal(err)
	}
	ref := Ref{ID: "system:" + def.ID, Version: def.Workflow.Version}
	actor := auth.Identity{
		Subject:     "test-member",
		Kind:        auth.ConsoleSession,
		WorkspaceID: domain.WorkspaceID,
	}
	ctx := auth.WithIdentity(t.Context(), actor)
	list, err := service.List(ctx)
	if err != nil || len(list) != 1 || list[0].Ref != ref {
		t.Fatal("每个已声明契约的算子只对应一个工作节点")
	}
	current, err := service.Get(ctx, Ref{ID: ref.ID})
	if err != nil || current.Ref != ref {
		t.Fatal("省略版本应读取算子契约版本")
	}
	current.Spec.Steps[0].Output = "changed"
	item, err := service.Get(ctx, ref)
	if err != nil || item.Spec.Steps[0].Output == "changed" {
		t.Fatal("调用方不能修改节点")
	}
	if _, err := service.Get(ctx, Ref{ID: ref.ID, Version: ref.Version + 1}); err == nil {
		t.Fatal("未登记版本不能退回当前版本")
	}
	actor.WorkspaceID = "other"
	if _, err := service.List(auth.WithIdentity(t.Context(), actor)); err == nil {
		t.Fatal("跨工作台读取列表应被拒绝")
	}
	if _, err := service.Get(t.Context(), ref); err == nil {
		t.Fatal("未登录读取定义应被拒绝")
	}
}

// TestNodeExampleOutputs 示例必须能走通执行时的输出投影，不接受错误的输出键和数组形状。
func TestNodeExampleOutputs(t *testing.T) {
	badKey := greeting.Definition()
	badKey.EpisodeMapping.Output = "bad key"
	badArray := greeting.Definition()
	badArray.ExampleOutput = []byte(`[]`)
	for _, def := range []operator.TaskDefinition{badKey, badArray} {
		if _, err := NewService(nil, []operator.TaskDefinition{def}); err == nil {
			t.Fatal("无效结果声明不应生成工作节点")
		}
	}
}

// TestStandaloneIsNotNode 只声明独立调用的算子不应自动出现在工作节点目录。
func TestStandaloneIsNotNode(t *testing.T) {
	def := builtin.Tasks(nil, nil, nil)[0].Definition
	def.Workflow = nil
	service, err := NewService(nil, []operator.TaskDefinition{def})
	if err != nil || len(service.choices) != 0 {
		t.Fatal("未声明模板时生成了工作节点")
	}
}
