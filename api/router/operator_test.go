// 本文件核对算子目录只通过控制台登录态读取，客户 API 不再公开目录。
package router_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestOperatorCatalogHTTP 验证旧客户目录已移除，当前目录由控制台会话读取且不泄露调用配置。
func TestOperatorCatalogHTTP(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)

	// 客户 Bearer 即使有效也不能读取已移除的目录及精确版本入口。
	requireStatus(t, call(routes, http.MethodGet, "/v1/operators", publicToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, "/v1/operators/test.alpha/versions/1", publicToken, "", "", ""), http.StatusNotFound)

	const catalogPath = "/internal/operators"
	requireStatus(t, accountCall(routes, http.MethodGet, catalogPath, nil, "", ""), http.StatusUnauthorized)

	listed := call(routes, http.MethodGet, catalogPath, consoleToken, "", "", "")
	requireStatus(t, listed, http.StatusOK)
	assertOperators(t, listed.Body.String(), []string{greetingTask, objectTask, actionTask, sopTask}, []string{"base_url", "api_key", "hello_world"})
	requireStatus(t, call(routes, http.MethodGet, catalogPath+"/hello_world", consoleToken, "", "", ""), http.StatusNotFound)
	for _, test := range []struct{ id, field string }{{objectTask, "view"}, {actionTask, "prompt_context"}, {sopTask, "candidates"}} {
		detail := call(routes, http.MethodGet, catalogPath+"/"+test.id, consoleToken, "", "", "")
		requireStatus(t, detail, http.StatusOK)
		assertOperators(t, detail.Body.String(), []string{test.id, test.field}, []string{"base_url", "api_key", "task_template"})
	}
}

// TestOperatorTemplatePairs 按浏览器读取的字段核对模板配对和演示开关，执行配置不应序列化。
func TestOperatorTemplatePairs(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)
	path := memberOperators + "/embodied_annotation_quality_check"
	response := call(routes, http.MethodGet, path, consoleToken, "", "", "")
	requireStatus(t, response, http.StatusOK)
	var detail struct {
		ResultView string `json:"result_view"`
		Examples   []struct {
			Input struct {
				Template string `json:"template_name"`
			} `json:"example_input"`
			Output struct {
				Template string `json:"template_name"`
			} `json:"example_output"`
			ShowVideo bool `json:"show_video"`
		} `json:"test_examples"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ResultView != "annotation_quality" || len(detail.Examples) != 5 {
		t.Fatal("质检详情缺少报告类型或示例")
	}
	for _, sample := range detail.Examples {
		name := sample.Input.Template
		video := name != "batch_report" && name != "hand_pose"
		if name == "" || name != sample.Output.Template || sample.ShowVideo != video {
			t.Fatal("示例模板、输出或样片不匹配")
		}
	}
	assertOperators(t, response.Body.String(), []string{"external_action", "setup_hint"}, []string{"TaskExecution", "ConfigRevision", "annotation-quality-model-v2", "api_key"})
}

// TestOperatorSetupHints 成员仅看到缺失连接类别，保存后重新读取即更新，不依赖上游探测。
func TestOperatorSetupHints(t *testing.T) {
	routes, _, admin, first, _ := permissionsFixture(t)
	member := loginCookie(t, routes, first.Email, account.Member)
	const modelSettings = `{"base_url":"https://model.example.test/v1","api_key":"fixture-secret"}`
	const qualityID = "embodied_annotation_quality_check"
	// check 逐项核对目录和详情一致，默认模型留空时仍须允许用户自行填写。
	check := func(wantModel, wantLake string) {
		t.Helper()
		list := accountCall(routes, http.MethodGet, memberOperators, member, "", "")
		cards := workflowResponse[struct {
			Items []operatortask.CatalogCard `json:"items"`
		}](t, list, http.StatusOK).Items
		if list.Header().Get("Cache-Control") != "no-store" || len(cards) < 6 {
			t.Fatal("目录应包含完整的已发布算子且不缓存")
		}
		for _, card := range cards {
			want := wantModel
			switch card.ID {
			case "las_embodied_precheck", "las_video_depth":
				want = wantLake
			case qualityID, objectTask, actionTask, sopTask:
			default:
				want = ""
			}
			response := accountCall(routes, http.MethodGet, memberOperators+"/"+card.ID, member, "", "")
			detail := workflowResponse[operatortask.TaskDetail](t, response, http.StatusOK)
			if string(card.MissingConnection) != want || string(detail.MissingConnection) != want {
				t.Fatalf("%s 的配置状态与依赖不符", card.ID)
			}
			if card.ID == qualityID && detail.ExampleModelField != "model_name" {
				t.Fatal("未配置默认模型须允许手填")
			}
			for _, secret := range []string{"fixture-secret", lasSecret, "model.example.test", "connection_revision", "config_revision"} {
				if strings.Contains(response.Body.String(), secret) || strings.Contains(list.Body.String(), secret) {
					t.Fatal("目录或详情泄露私有配置")
				}
			}
		}
	}
	check("model", "las")
	requireStatus(t, accountCall(routes, http.MethodPut, "/internal/admin/model-connection", admin, consoleOrigin, modelSettings), http.StatusOK)
	check("", "las")
	requireStatus(t, accountCall(routes, http.MethodPut, lasSettingsPath, admin, consoleOrigin, lasSettingsBody), http.StatusOK)
	check("", "")
}
