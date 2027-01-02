// 本文件用真实路由验证广场读取工作空间登记，不从内存补回缺失登记。
package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestOperatorDirectoryUsesWorkspaceRegistry 检查默认装配后的目录、公开契约及工作空间范围。
func TestOperatorDirectoryUsesWorkspaceRegistry(t *testing.T) {
	db := newMemberTestDatabase(t).WithContext(t.Context())
	routes, _ := assembleTaskRoutes(t, db, nil)
	detailPath := memberOperators + "/" + greetingTask
	response := call(routes, http.MethodGet, detailPath, consoleToken, "", "", "")
	requireStatus(t, response, http.StatusOK)
	var detail operatortask.TaskDetail
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil || detail.ID != greetingTask || len(detail.ExampleOutput) == 0 {
		t.Fatalf("已登记的算子详情应有对应示例：%v", err)
	}
	var item entity.OperatorRegistration
	scope := "workspace_id = ? AND operator_id = ?"
	if err := db.Where(scope, domain.WorkspaceID, greetingTask).Take(&item).Error; err != nil {
		t.Fatal(err)
	}
	item.WorkspaceID = "fixture_other_workspace"
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where(scope, domain.WorkspaceID, greetingTask).Delete(&entity.OperatorRegistration{}).Error; err != nil {
		t.Fatal(err)
	}
	// 已下架的算子可能仍被历史任务引用，单有登记不能获得展示或执行权限。
	retired := entity.OperatorRegistration{
		WorkspaceID: domain.WorkspaceID,
		OperatorID:  "retired_operator",
	}
	if err := db.Create(&retired).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(routes, http.MethodGet, memberOperators+"/"+retired.OperatorID, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "retired", retired.OperatorID, robot, false), http.StatusNotFound)
	response = call(routes, http.MethodGet, memberOperators, consoleToken, "", "", "")
	requireStatus(t, response, http.StatusOK)
	var list struct {
		Items []operator.TaskSummary `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil || len(list.Items) != 6 {
		t.Fatalf("目录必须只返回工作空间内的登记：%v", err)
	}
	for _, item := range list.Items {
		if item.ID == greetingTask || item.ID == retired.OperatorID {
			t.Fatal("其他工作台或已下架的登记不能进入目录")
		}
	}
	requireStatus(t, call(routes, http.MethodGet, detailPath, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "missing", greetingTask, robot, false), http.StatusNotFound)
}

// TestPublishedOperatorsFirstCall 验证新建成员和 API Key 均可直接受理全部已发布算子。
// 只在临时工作台写入模拟连接，不启动执行池或访问外部服务。
func TestPublishedOperatorsFirstCall(t *testing.T) {
	routes, db, manager, first, second := permissionsFixture(t)
	member := loginKey(t, routes, first.Email, account.Member)
	other := loginKey(t, routes, second.Email, account.Member)
	const modelSettings = `{"base_url":"https://model.example.test/v1","api_key":"fixture-key","default_model":"fixture-model"}`
	requireStatus(t, accountCall(routes, http.MethodPut, "/internal/admin/model-connection", manager, consoleOrigin, modelSettings), http.StatusOK)
	requireStatus(t, accountCall(routes, http.MethodPut, lasSettingsPath, manager, consoleOrigin, lasSettingsBody), http.StatusOK)
	issued := accountCall(routes, http.MethodPost, "/internal/tokens", manager, consoleOrigin, `{"name":"自动化调用"}`)
	key := workflowResponse[admin.IssuedToken](t, issued, http.StatusCreated)
	ids, err := builtin.IDs()
	if err != nil || len(ids) == 0 {
		t.Fatal("读取发布清单失败", err)
	}
	// 通过模拟解析器隔离测试环境，避免外部网络影响输入检查。
	routes, _ = assembleVideoTaskRoutes(t, db, nil, &http.Client{}, lasResolver{})
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			response := accountCall(routes, http.MethodGet, memberOperators+"/"+id, member, "", "")
			detail := workflowResponse[operatortask.TaskDetail](t, response, http.StatusOK)
			if strings.Contains(response.Body.String(), `"availability"`) {
				t.Fatal("目录不得附加独立开通状态")
			}
			customer := submitOperator(routes, clientOperators, key.Secret, "first-"+id, id, string(detail.ExampleInput), false)
			apiTask := taskReceipt(t, customer, http.StatusAccepted, "PENDING")
			input := operatortask.TaskSubmit{
				TaskRef:         operatortask.TaskRef{OperatorID: id},
				Data:            detail.ExampleInput,
				ConfirmExternal: detail.ExternalData != "",
			}
			request := httptest.NewRequest(http.MethodPost, memberOperators+"/submit", strings.NewReader(testDatasetJSON(t, input)))
			request.Header.Set("Authorization", "Bearer "+member)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", consoleOrigin)
			request.Header.Set("Idempotency-Key", "first-"+id)
			submitted := httptest.NewRecorder()
			routes.ServeHTTP(submitted, request)
			task := taskReceipt(t, submitted, http.StatusAccepted, "PENDING")
			if task.Metadata.ID == apiTask.Metadata.ID {
				t.Fatal("两类凭证不能共用幂等回执")
			}
			query := operatortask.TaskPoll{
				TaskRef: input.TaskRef,
				ID:      task.Metadata.ID,
			}
			body := testDatasetJSON(t, query)
			for _, authKey := range []string{other, manager} {
				requireStatus(t, accountCall(routes, http.MethodPost, memberOperators+"/poll", authKey, consoleOrigin, body), http.StatusNotFound)
			}
			taskReceipt(t, accountCall(routes, http.MethodPost, memberOperators+"/poll", member, consoleOrigin, body), http.StatusOK, "PENDING")
		})
	}
}
