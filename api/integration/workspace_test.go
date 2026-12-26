// 本文件验证工作流归属不依赖项目或平台角色。
package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// TestWorkspaceCreation 验证成员共用资源，以及历史个人记录不被公开。
func TestWorkspaceCreation(t *testing.T) {
	routes, db, platform, first, second := permissionsFixture(t)
	legacy := entity.Workflow{Project: first.ID, ID: "legacy-workflow", Name: "旧个人工作流", Revision: 1, Graph: json.RawMessage(`{"nodes":[],"edges":[]}`)}
	if err := db.WithContext(t.Context()).Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	owner := loginCookie(t, routes, first.Email, account.User)
	outsider := loginCookie(t, routes, second.Email, account.User)
	for _, cookie := range []*http.Cookie{owner, outsider, platform} {
		initial := accountCall(routes, "GET", workspaceWorkflows, cookie, "", "")
		requireStatus(t, initial, http.StatusOK)
		var list struct {
			Items []workflow.Draft `json:"items"`
		}
		if err := json.Unmarshal(initial.Body.Bytes(), &list); err != nil || list.Items == nil || len(list.Items) != 0 {
			t.Fatal("新账号不应拥有预置工作流")
		}
	}
	const name = `{"name":"标注流水线"}`
	requireStatus(t, accountCall(routes, "POST", workspaceWorkflows, nil, consoleOrigin, name), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", workspaceWorkflows, owner, otherOrigin, name), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(routes, workspaceWorkflows, owner, consoleOrigin, "owner-field", `{"name":"尝试指定归属","user_id":"other"}`), http.StatusBadRequest)
	created := keyedConsolePost(routes, workspaceWorkflows, owner, consoleOrigin, "first-workflow", name)
	requireStatus(t, created, http.StatusCreated)
	var draft workflow.Draft
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil || draft.ID == "" {
		t.Fatal("新建工作流未返回标识")
	}
	path := workspaceWorkflows + "/" + draft.ID
	for _, cookie := range []*http.Cookie{platform, outsider} {
		requireStatus(t, accountCall(routes, "GET", path, cookie, "", ""), http.StatusOK)
		requireStatus(t, accountCall(routes, "GET", workspaceWorkflows+"/"+legacy.ID, cookie, "", ""), http.StatusNotFound)
		listed := accountCall(routes, "GET", workspaceWorkflows, cookie, "", "")
		requireStatus(t, listed, http.StatusOK)
		if !strings.Contains(listed.Body.String(), draft.ID) || strings.Contains(listed.Body.String(), legacy.ID) {
			t.Fatal("列表必须只包含共享工作流")
		}
	}
	requireStatus(t, keyedConsoleRequest(routes, "PATCH", path, outsider, consoleOrigin, "shared-rename", `{"name":"共同编辑"}`), http.StatusOK)
	requireStatus(t, accountCall(routes, "PATCH", usersPath+"/"+first.ID, platform, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "GET", path, owner, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "GET", path, outsider, "", ""), http.StatusOK)
	requireStatus(t, accountCall(routes, "GET", "/internal/me/projects", owner, "", ""), http.StatusNotFound)
}

// TestInvitationConsumption 验证同一链接竞争时只建一个成员，过期链接不可用。
func TestInvitationConsumption(t *testing.T) {
	routes, db, platform, first, _ := permissionsFixture(t)
	member := loginCookie(t, routes, first.Email, account.User)
	requireStatus(t, accountCall(routes, "POST", "/internal/admin/invitations", member, consoleOrigin, `{"email":"blocked@example.test"}`), http.StatusForbidden)
	token := issueTestInvitation(t, routes, platform, "parallel@example.test")
	results := parallelCalls(3, func(_ int) *httptest.ResponseRecorder {
		return acceptTestInvitation(routes, token)
	})
	accepted := 0
	for _, result := range results {
		if result.Code == http.StatusNoContent {
			accepted++
		} else {
			requireStatus(t, result, http.StatusBadRequest)
		}
	}
	if accepted != 1 {
		t.Fatalf("接受邀请应只成功一次，得到 %d 次", accepted)
	}
	expired := issueTestInvitation(t, routes, platform, "expired@example.test")
	if err := db.WithContext(t.Context()).Model(&entity.Invitation{}).Where("email = ?", "expired@example.test").Update("expires_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, acceptTestInvitation(routes, expired), http.StatusBadRequest)
}
