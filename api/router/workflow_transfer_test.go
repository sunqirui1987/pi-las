// 本文件以真实成员路由和隔离 PostgreSQL 验证文件往返、拒绝路径及事务边界。
package router_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"gorm.io/gorm"
)

const (
	importPath  = consoleWorkflows + "/import"
	previewPath = importPath + "/preview"
	exportPath  = consoleWorkflows + "/export"
	emptyFlow   = `{"name":"未连接","graph":{"nodes":[],"edges":[]}}`
)

// transferPost 使用当前成员按真实控制台协议提交。
func transferPost(t *testing.T, routes http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "", testDatasetJSON(t, body))
}

// importFiles 提交一组原始文件及其中的选中序号。
func importFiles(t *testing.T, routes http.Handler, files []string, choices ...workflow.ImportChoice) []workflow.Summary {
	t.Helper()
	res := transferPost(t, routes, importPath, map[string]any{"files": files, "selection": choices})
	return workflowResponse[struct{ Items []workflow.Summary }](t, res, http.StatusCreated).Items
}

// transferDetail 从服务器重新加载定义，避免只检查提交回显。
func transferDetail(t *testing.T, routes http.Handler, id string) workflow.Detail {
	t.Helper()
	return workflowResponse[workflow.Detail](t, call(routes, http.MethodGet, consoleWorkflows+"/"+id, consoleToken, "", "", ""), http.StatusOK)
}

// TestWorkflowTransfer 从八份真实创建请求导入，批量导出再选择子集，验证副本互不干扰。
func TestWorkflowTransfer(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := assemblePublishedRoutes(t, db, nil, &http.Client{Transport: &acceptanceCloud{}}, lasResolver{}, 1)
	paths, err := filepath.Glob("../../scripts/acceptance/workflows/*.json")
	if err != nil || len(paths) != 8 {
		t.Fatal("缺少八份画布示例")
	}
	var files []string
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, string(raw))
	}
	var logs bytes.Buffer
	logger := logging.New(&logs)
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	res := transferPost(t, logged, previewPath, map[string][]string{"files": files})
	rows := workflowResponse[struct{ Items []workflow.ImportPreview }](t, res, http.StatusOK).Items
	if len(rows) != len(files) || rows[0].Inputs != 2 || rows[0].Operators != 2 {
		t.Fatal("追加画布的预览统计错误")
	}
	var choices []workflow.ImportChoice
	for _, row := range rows {
		if row.Problem != "" || row.Draft != "" {
			t.Fatalf("示例未通过校验 %+v", row)
		}
		choices = append(choices, row.ImportChoice)
	}
	created := importFiles(t, logged, files, choices...)
	if len(created) != 8 {
		t.Fatal("批量新建数量有误")
	}
	var ids []string
	for i, row := range created {
		var source workflow.Change
		if err := json.Unmarshal([]byte(files[i]), &source); err != nil {
			t.Fatal(err)
		}
		detail := transferDetail(t, logged, row.ID)
		for j := range detail.Graph.Nodes {
			detail.Graph.Nodes[j].Name = ""
		}
		if detail.Revision != 1 || source.Name != detail.Name || !reflect.DeepEqual(source.Graph, detail.Graph) {
			t.Fatalf("第 %d 条画布的绑定、顺序或布局改变", i+1)
		}
		ids = append(ids, row.ID)
	}
	exported := transferPost(t, logged, exportPath, map[string][]string{"ids": ids})
	file := workflowResponse[workflow.ExportFile](t, exported, http.StatusOK)
	if len(file.Values) != 1 || len(file.Names) != 8 || !strings.Contains(file.Content, "pi-las.workflows") {
		t.Fatal("明文预览或批量文件不完整")
	}
	for _, field := range []string{"workflow_id", "revision", "creator", "workspace_id", "dataset_id", "run_id"} {
		if strings.Contains(file.Content, field) {
			t.Fatal("导出包含运行或身份字段", field)
		}
	}
	copyRows := importFiles(t, logged, []string{file.Content}, choices[2], choices[0])
	if len(copyRows) != 2 || copyRows[0].ID == ids[2] || copyRows[1].ID == ids[0] {
		t.Fatal("重复导入同名画布必须创建新编号")
	}
	original := transferDetail(t, logged, ids[2])
	copyFlow := transferDetail(t, logged, copyRows[0].ID)
	if !reflect.DeepEqual(copyFlow.Graph, original.Graph) || !reflect.DeepEqual(transferDetail(t, logged, copyRows[1].ID).Graph, transferDetail(t, logged, ids[0]).Graph) {
		t.Fatal("批量文件再导入时发生顺序或内容变化")
	}
	copyFlow.Graph.Nodes[0].X += 1
	updateCacheGraph(t, logged, copyFlow)
	if !reflect.DeepEqual(original, transferDetail(t, logged, ids[2])) {
		t.Fatal("编辑副本改变了来源")
	}
	single := transferPost(t, logged, exportPath, map[string][]string{"ids": ids[:1]})
	one := workflowResponse[workflow.ExportFile](t, single, http.StatusOK)
	requireStatus(t, call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", one.Content), http.StatusCreated)
	assertWorkflowTaskCount(t, db, 0)
	if !strings.Contains(logs.String(), "workflow.imported") || !strings.Contains(logs.String(), "workflow.exported") || strings.Contains(logs.String(), "核对每段动作") || strings.Contains(logs.String(), file.Names[0]) {
		t.Fatal("文件日志未记录提交结果或暴露了文件内容")
	}
}

// TestWorkflowTransferRejection 验证身份范围、格式限制、逐项禁用和提交时重新校验。
func TestWorkflowTransferRejection(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := workflowFixture(t, db, nil)
	for _, path := range []string{previewPath, importPath, exportPath} {
		requireStatus(t, call(routes, http.MethodPost, path, "", consoleOrigin, "", "{}"), http.StatusUnauthorized)
		requireStatus(t, call(routes, http.MethodPost, path, consoleToken, "https://outside.example.test", "", "{}"), http.StatusForbidden)
	}
	for _, raw := range []string{
		`{"name":"a","name":"b","graph":{}}`,
		`{"name":"a","graph":{"nodes":[],"edges":[]},"creator":"x"}`,
		`{"format":"pi-las.workflows","version":2,"workflows":[]}`,
		emptyFlow + strings.Repeat(" ", workflow.MaxDefinitionBytes),
		emptyFlow + strings.Repeat(" ", 4<<20),
		emptyFlow + emptyFlow,
	} {
		requireStatus(t, transferPost(t, routes, previewPath, map[string][]string{"files": {raw}}), http.StatusBadRequest)
	}
	bad := `{"name":"旧节点","graph":{"nodes":[{"id":"old","ref":{"node_id":"object_actions","version":1}}],"edges":[]}}`
	files := []string{emptyFlow, bad}
	res := transferPost(t, routes, previewPath, map[string][]string{"files": files})
	rows := workflowResponse[struct{ Items []workflow.ImportPreview }](t, res, http.StatusOK).Items
	if len(rows) != 2 || rows[0].Draft == "" || !strings.Contains(rows[1].Problem, "object_actions") {
		t.Fatal("未区分草稿与缺失版本")
	}
	for _, choice := range []workflow.ImportChoice{{Number: 1, Name: "重复"}, {Number: 3, Name: "越界"}, {Number: 2, Name: "旧节点"}} {
		req := map[string]any{"files": files, "selection": []workflow.ImportChoice{rows[0].ImportChoice, choice}}
		requireStatus(t, transferPost(t, routes, importPath, req), http.StatusBadRequest)
	}
	created := importFiles(t, routes, files, workflow.ImportChoice{Number: 1, Name: "独立副本"})
	if len(created) != 1 || created[0].Name != "独立副本" {
		t.Fatal("仅选有效项失败")
	}
	// 同一库中的其他工作台即使存在对应编号，也不能随本工作台的有效项一起导出。
	foreign := entity.WorkflowDefinition{
		ID:          "outside",
		WorkspaceID: "another-workspace",
		Creator:     "other",
		Revision:    1,
		Name:        "外部画布",
		Graph:       []byte(`{"nodes":[],"edges":[]}`),
	}
	if err := db.WithContext(t.Context()).Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, transferPost(t, routes, exportPath, map[string][]string{"ids": {created[0].ID, "outside"}}), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodDelete, consoleWorkflows+"/"+created[0].ID, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
	requireStatus(t, transferPost(t, routes, exportPath, map[string][]string{"ids": {created[0].ID}}), http.StatusNotFound)
}

// TestWorkflowImportRollback 模拟第二条插入中断，首条同样不得保留，预览也不能写库。
func TestWorkflowImportRollback(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := workflowFixture(t, db, nil)
	files := []string{emptyFlow, emptyFlow}
	requireStatus(t, transferPost(t, routes, previewPath, map[string][]string{"files": files}), http.StatusOK)
	attempts := 0
	// failSecond 仅拦截本次临时库的工作流定义写入。
	failSecond := func(tx *gorm.DB) {
		if tx.Statement.Table != (entity.WorkflowDefinition{}).TableName() {
			return
		}
		attempts++
		if attempts == 2 {
			tx.AddError(errors.New("模拟第二次创建失败"))
		}
	}
	if err := db.Callback().Create().Before("gorm:create").Register("workflow:interrupt", failSecond); err != nil {
		t.Fatal(err)
	}
	choices := []workflow.ImportChoice{{Number: 1, Name: "甲"}, {Number: 2, Name: "乙"}}
	res := transferPost(t, routes, importPath, map[string]any{"files": files, "selection": choices})
	problem := workflowResponse[domain.Error](t, res, http.StatusInternalServerError)
	if problem.Code != "IMPORT_ROLLED_BACK" || !strings.Contains(problem.Message, "第 2 项") {
		t.Fatal("未标识回滚的位置")
	}
	var count int64
	err := db.WithContext(t.Context()).Model(&entity.WorkflowDefinition{}).Where("workspace_id = ?", domain.WorkspaceID).Count(&count).Error
	if err != nil || attempts != 2 || count != 0 {
		t.Fatalf("事务回滚异常，写入次数 %d，保留 %d，错误 %v", attempts, count, err)
	}
	if len(importFiles(t, routes, files, choices...)) != 2 {
		t.Fatal("中断后重新导入失败")
	}
}

// TestWorkflowTransferPrimary 验证两种主轨选择、逆序入边和预览位置的文件往返。
func TestWorkflowTransferPrimary(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := assemblePublishedRoutes(t, db, nil, &http.Client{Transport: &acceptanceCloud{}}, lasResolver{}, 1)
	const source = `{
        "name":"双动作分支",
        "graph":{
            "primary":"join",
            "nodes":[
                {"id":"a","ref":{"node_id":"system:embodied_action_timeline","version":2},"x":310,"y":-160},
                {"id":"b","ref":{"node_id":"system:embodied_action_timeline","version":2},"x":310,"y":0},
                {"id":"join","kind":"join","primary":"a","x":620,"y":0}
            ],
            "preview":{"x":1200,"y":-40},
            "edges":[
                {"from":"input","to":"a"},{"from":"input","to":"b"},
                {"from":"b","to":"join"},{"from":"a","to":"join"},
                {"from":"join","to":"output"},{"from":"output","to":"preview"}
            ]
        }
    }`
	choice := workflow.ImportChoice{Number: 1, Name: "双动作分支"}
	rows := importFiles(t, routes, []string{source}, choice)
	res := transferPost(t, routes, exportPath, map[string][]string{"ids": {rows[0].ID}})
	file := workflowResponse[workflow.ExportFile](t, res, http.StatusOK)
	var original, copyFlow workflow.Change
	if err := json.Unmarshal([]byte(source), &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(file.Content), &copyFlow); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, copyFlow) {
		t.Fatal("主轨、入边顺序或预览位置发生变化")
	}
}
