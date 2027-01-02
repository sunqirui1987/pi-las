// 本文件核对所有内嵌画布、采集任务对应关系及工作台重复安装行为。
package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestEmbeddedWorkflows 在无云端连接时逐条编译，拒绝孤立分支、缺失数据源和依赖手工标注的 LAS 画布。
func TestEmbeddedWorkflows(t *testing.T) {
	ctx := auth.WithIdentity(t.Context(), auth.Identity{Kind: auth.ConsoleSession, WorkspaceID: domain.WorkspaceID, Subject: "member"})
	definitions := builtin.Definitions()
	covered := make(map[string]bool)
	nodes, err := worknode.NewService(nil, definitions)
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct{ Workflows []workflow.Change }
	if err := json.Unmarshal([]byte(sampleWorkflows), &bundle); err != nil {
		t.Fatal(err)
	}
	if len(bundle.Workflows) != 11 || len(sampleInputs) != len(bundle.Workflows) {
		t.Fatal("画布或输入清单不完整")
	}
	used := make(map[string]bool)
	for i, flow := range bundle.Workflows {
		if !strings.HasPrefix(flow.Name, fmt.Sprintf("SO-101 %02d ", i+1)) {
			t.Fatal("输入顺序与画布编号不一致")
		}
		if err := graph.ValidateDraft(ctx, &flow.Graph, nodes); err != nil {
			t.Fatal(flow.Name, err)
		}
		plan, err := graph.Compile(ctx, flow.Graph, nodes, graph.ModeAll, "")
		if err != nil {
			t.Fatal(flow.Name, err)
		}
		input := sampleInputs[i]
		used[input.main] = true
		if len(plan.Inputs) != len(input.extra)+1 || !slices.Contains(plan.Inputs, graph.InputNode) {
			t.Fatal(flow.Name, "主输入或分支数错误")
		}
		for _, key := range input.extra {
			if !slices.Contains(plan.Inputs, key) {
				t.Fatal(flow.Name, "缺少追加输入", key)
			}
			used[key+"-full"] = true
		}
		if len(plan.Work) != []int{3, 2, 2, 1, 2, 1, 1, 2, 0, 0, 0}[i] {
			t.Fatal(flow.Name, "工作节点数量错误")
		}
		for _, node := range plan.Work {
			for _, bound := range node.Spec.Steps {
				covered[bound.OperatorID] = true
			}
			for _, step := range node.Steps {
				if i >= 5 {
					if step.Template != "so101_front" || len(step.Bindings) != 1 || step.Bindings[0].Camera != storage.SampleFrontCamera {
						t.Fatal(flow.Name, "需要公开样例正面短片")
					}
					continue
				}
				model := false
				for _, field := range step.Bindings {
					if field.Target == "/model_name" && field.Source == "literal" && len(field.Value) > 2 {
						model = true
					}
				}
				if !model {
					t.Fatal(flow.Name, "模型依赖了工作台预填值")
				}
			}
		}
	}
	for _, def := range definitions {
		if def.Workflow != nil && !covered[def.ID] {
			t.Errorf("实录画布缺少已发布的工作流算子 %s", def.ID)
		}
	}
	for _, spec := range recordings {
		if !used[spec.key] || !used[spec.key+"-full"] {
			t.Fatal("有录制未被工作流覆盖", spec.key)
		}
	}
}

// TestSampleInstallation 在隔离库验证匿名拒绝、并发安装、重复复用与编辑冲突的整批回滚。
func TestSampleInstallation(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t)
	if err := migration.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	input := account.CreateInput{Name: "样例成员", Email: "member@example.test", Password: "test-sample-password"}
	if err := accounts.Bootstrap(ctx, input); err != nil {
		t.Fatal(err)
	}
	profile, err := accounts.VerifyMember(ctx, input.Email, input.Password)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := worknode.NewService(nil, builtin.Definitions())
	if err != nil {
		t.Fatal(err)
	}
	flows := workflow.NewService(db, nodes, nil)
	if _, err := flows.EnsureSamples(ctx, sampleWorkflows); err == nil {
		t.Fatal("匿名安装成功")
	}
	actor := account.WorkspaceIdentity(profile)
	ctx = auth.WithIdentity(ctx, actor)
	var group sync.WaitGroup
	var attempts [2]error
	for i := range attempts {
		group.Go(func() {
			_, attempts[i] = flows.EnsureSamples(ctx, sampleWorkflows)
		})
	}
	group.Wait()
	if attempts[0] != nil && attempts[1] != nil {
		t.Fatal(attempts)
	}
	before, err := flows.EnsureSamples(ctx, sampleWorkflows)
	if err != nil || len(before) != len(sampleInputs) {
		t.Fatal("并发后未能复用", err)
	}
	after, err := flows.EnsureSamples(ctx, sampleWorkflows)
	if err != nil || len(after) != len(before) {
		t.Fatal("重复安装失败", err)
	}
	for i, row := range after {
		if row.ID != before[i].ID || row.Revision != 1 {
			t.Fatal("重复安装改写了画布")
		}
	}
	last := after[len(after)-1]
	last.Graph.Nodes[0].X += 15
	if _, err := flows.Save(ctx, last.ID, workflow.Change{Name: last.Name, Revision: last.Revision, Graph: last.Graph}); err != nil {
		t.Fatal(err)
	}
	if err := flows.Delete(ctx, after[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := flows.EnsureSamples(ctx, sampleWorkflows); err == nil {
		t.Fatal("未保护用户修改")
	}
	var count int64
	err = db.WithContext(ctx).Model(&entity.WorkflowDefinition{}).Where("workspace_id = ? AND revision > 0", actor.WorkspaceID).Count(&count).Error
	if err != nil || count != 10 {
		t.Fatal("冲突前插入的画布未回滚", err)
	}
}
