// 本文件核对算子目录只通过控制台登录态读取，客户 API 不再公开目录。
package router_test

import (
	"encoding/json"
	"net/http"
	"testing"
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
	assertOperators(t, response.Body.String(), []string{"external_action", "setup_hint"}, []string{"TaskExecution", "ConfigRevision", "annotation-quality-seed-v1", "api_key"})
}
