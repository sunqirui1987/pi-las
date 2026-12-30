// 本文件离线检查代码发布清单中的每个算子和每个组合版本，不连接模型或数据库。
package builtin

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	operatorbuiltin "github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// TestPublishedNodes 确保显式声明工作流能力的算子生成单步节点，所有组合均能按版本解析和映射输出。
func TestPublishedNodes(t *testing.T) {
	var operators []operator.TaskDefinition
	expected := make(map[worknode.Ref]int)
	for _, task := range operatorbuiltin.Tasks(nil, nil, nil) {
		operators = append(operators, task.Definition)
		if schema := task.Definition.Workflow; schema != nil {
			expected[worknode.Ref{ID: "system:" + task.Definition.ID, Version: schema.Version}] = 1
		}
	}
	definitions := Definitions()
	for _, node := range definitions {
		expected[node.Ref] = len(node.Spec.Steps)
	}
	nodes, err := worknode.NewService(nil, operators, definitions...)
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithIdentity(t.Context(), auth.Identity{
		Subject:     "test-member",
		Kind:        auth.ConsoleSession,
		WorkspaceID: domain.WorkspaceID,
	})
	for ref, count := range expected {
		node, err := nodes.Get(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if !node.Ready || len(node.Spec.Steps) != count || len(node.Fields) != count {
			t.Fatalf("节点 %s v%d 的算子步骤与字段契约不一致", ref.ID, ref.Version)
		}
	}
}
