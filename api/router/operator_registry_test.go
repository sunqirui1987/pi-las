// 本文件用真实路由验证广场读取工作空间登记，不从内存补回缺失登记。
package router_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestOperatorDirectoryUsesWorkspaceRegistry 检查默认装配后的目录、公开契约及工作空间范围。
func TestOperatorDirectoryUsesWorkspaceRegistry(t *testing.T) {
	db := newMemberTestDatabase(t).WithContext(t.Context())
	routes, _, _ := assembleTaskRoutes(t, db, nil)
	detailPath := memberOperators + "/hello_world"
	response := call(routes, http.MethodGet, detailPath, consoleToken, "", "", "")
	requireStatus(t, response, http.StatusOK)
	var detail operatortask.TaskDetail
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil || detail.Availability != "UNAVAILABLE" || len(detail.ExampleOutput) == 0 {
		t.Fatalf("登记不能等同于可运行，且公开契约应有示例：%v", err)
	}
	var item entity.OperatorRegistration
	scope := "workspace_id = ? AND operator_id = ?"
	if err := db.Where(scope, domain.WorkspaceID, helloTask).Take(&item).Error; err != nil {
		t.Fatal(err)
	}
	item.WorkspaceID = "fixture_other_workspace"
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where(scope, domain.WorkspaceID, helloTask).Delete(&entity.OperatorRegistration{}).Error; err != nil {
		t.Fatal(err)
	}
	response = call(routes, http.MethodGet, memberOperators, consoleToken, "", "", "")
	requireStatus(t, response, http.StatusOK)
	var list struct {
		Items []operator.TaskSummary `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil || len(list.Items) != 3 {
		t.Fatalf("目录必须只返回工作空间内的登记：%v", err)
	}
	for _, item := range list.Items {
		if item.ID == helloTask {
			t.Fatal("工作空间外的登记不能进入目录")
		}
	}
	requireStatus(t, call(routes, http.MethodGet, detailPath, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "missing", helloTask, robot, false), http.StatusNotFound)
}
