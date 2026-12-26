package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/admin"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"gorm.io/gorm"
)

// permissionsFixture 建立三个可独立登录的账号。
func permissionsFixture(t *testing.T) (http.Handler, *gorm.DB, *http.Cookie, account.Profile, account.Profile) {
	t.Helper()
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	platform := account.CreateInput{Name: "平台", Email: "platform@example.test", Password: testPassword}
	if err := accounts.Bootstrap(t.Context(), platform); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, nil)
	manager := loginCookie(t, routes, platform.Email, account.PlatformAdmin)
	reader := addTestUser(t, routes, manager, "reader@example.test")
	writer := addTestUser(t, routes, manager, "writer@example.test")
	return routes, db, manager, reader, writer
}

// addTestUser 经真实邀请流程创建成员并返回其资料。
func addTestUser(t *testing.T, routes http.Handler, manager *http.Cookie, email string) account.Profile {
	t.Helper()
	token := issueTestInvitation(t, routes, manager, email)
	requireStatus(t, acceptTestInvitation(routes, token), http.StatusNoContent)
	listed := accountCall(routes, "GET", usersPath, manager, "", "")
	requireStatus(t, listed, http.StatusOK)
	var members []account.Profile
	if err := json.Unmarshal(listed.Body.Bytes(), &members); err != nil {
		t.Fatal("无法读取成员目录")
	}
	for _, member := range members {
		if member.Email == email && member.ID != "" {
			return member
		}
	}
	t.Fatal("未收到有效账号标识")
	return account.Profile{}
}

// issueTestInvitation 以管理员身份签发一次性邀请。
func issueTestInvitation(t *testing.T, routes http.Handler, manager *http.Cookie, email string) string {
	t.Helper()
	issued := accountCall(routes, "POST", "/internal/admin/invitations", manager, consoleOrigin, `{"email":"`+email+`"}`)
	requireStatus(t, issued, http.StatusCreated)
	var invitation account.IssuedInvitation
	if err := json.Unmarshal(issued.Body.Bytes(), &invitation); err != nil || invitation.Token == "" {
		t.Fatal("缺少邀请凭证")
	}
	return invitation.Token
}

// acceptTestInvitation 用不带会话的同源请求兑换邀请。
func acceptTestInvitation(routes http.Handler, token string) *httptest.ResponseRecorder {
	body := `{"name":"测试成员","token":"` + token + `","password":"` + testPassword + `"}`
	return accountCall(routes, "POST", "/internal/auth/invitations/accept", nil, consoleOrigin, body)
}

// TestKodoPermissionIsolation 验证 S3 地址保存及回读，交互与自动化权限独立；七牛路由查询为模拟。
func TestKodoPermissionIsolation(t *testing.T) {
	routes, db, platform, first, second := permissionsFixture(t)
	reader := loginCookie(t, routes, first.Email, account.User)
	writer := loginCookie(t, routes, second.Email, account.User)
	alpha := "/internal/admin/storage"
	beta := usersPath + "/" + second.ID + "/storage"
	const downloadOrigin = "https://samples.s3.cn-south-1.qiniucs.com"
	payload := `{"bucket":"samples","prefix":"lab/","download_origin":"` + downloadOrigin + `","access_key":"fake-key","secret_key":"fake-secret"}`
	mismatched := strings.Replace(payload, "samples.s3.", "other.s3.", 1)
	requireStatus(t, accountCall(routes, "POST", alpha, platform, consoleOrigin, mismatched), http.StatusBadRequest)
	requireStatus(t, accountCall(routes, "POST", alpha, platform, consoleOrigin, payload), http.StatusNoContent)
	listed := accountCall(routes, "GET", alpha, platform, "", "")
	requireStatus(t, listed, http.StatusOK)
	var connections []admin.Grant
	if err := json.Unmarshal(listed.Body.Bytes(), &connections); err != nil || len(connections) != 1 || connections[0].ID == "" {
		t.Fatal("管理区未返回连接标识")
	}
	if strings.Contains(listed.Body.String(), "fake-") || strings.Contains(listed.Body.String(), "allow_upload") {
		t.Fatal("管理区不应回显连接凭证")
	}
	if connections[0].DownloadOrigin != downloadOrigin {
		t.Fatal("管理区未回读保存的 S3 地址")
	}
	id := connections[0].ID
	connectionPath := alpha + "/" + id
	requireStatus(t, accountCall(routes, "PUT", beta+"/"+id, platform, consoleOrigin, payload), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", alpha, reader, "", ""), http.StatusForbidden)
	locations := "/internal/datasets/locations"
	assertLocation(t, routes, locations, reader, id)
	assertLocation(t, routes, locations, writer, id)
	personal := accountCall(routes, "GET", "/internal/storage", reader, "", "")
	requireStatus(t, personal, http.StatusNotFound)
	repo, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	automation := auth.WithIdentity(t.Context(), auth.Identity{Subject: "client", ProjectID: domain.WorkspaceID, Kind: auth.ProjectToken})
	location := kodo.Location{ConnectionID: id, Bucket: "samples", Prefix: "lab/sub/"}
	if _, err := repo.ReadConnection(automation, domain.WorkspaceID, location); err == nil {
		t.Fatal("自动化不得继承个人读取权限")
	}
	requireStatus(t, accountCall(routes, "PUT", connectionPath+"/automation", platform, consoleOrigin, `{"can_read":true}`), http.StatusNoContent)
	if _, err := repo.ReadConnection(automation, domain.WorkspaceID, location); err != nil {
		t.Fatal("独立授予的自动化读权限未生效")
	}
	assertLocation(t, routes, locations, writer, id)
	requireStatus(t, accountCall(routes, "PATCH", connectionPath, platform, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	assertLocation(t, routes, locations, reader, "")
	if _, err := repo.ReadConnection(automation, domain.WorkspaceID, location); err == nil {
		t.Fatal("停用目录后自动化读取应立即拒绝")
	}

}

// assertLocation 检查数据集选择器只收到预期连接；空标识表示没有可读目录。
func assertLocation(t *testing.T, routes http.Handler, path string, cookie *http.Cookie, id string) {
	t.Helper()
	response := accountCall(routes, "GET", path, cookie, "", "")
	requireStatus(t, response, http.StatusOK)
	var page struct {
		Items []kodo.Location `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal("无法读取授权目录")
	}
	if id == "" && len(page.Items) != 0 || id != "" && (len(page.Items) != 1 || page.Items[0].ConnectionID != id) {
		t.Fatal("返回了不符合预期的授权目录")
	}
}

// TestOperatorWorkspaceDirectory 验证共享目录范围、精确版本和画布分页。
func TestOperatorWorkspaceDirectory(t *testing.T) {
	routes, db, _, first, second := permissionsFixture(t)
	cookie := loginCookie(t, routes, first.Email, account.User)
	other := loginCookie(t, routes, second.Email, account.User)
	body := json.RawMessage(`{"name":"测试算子","inputs":{"input":{"data_type":"pi.lerobot.dataset@1","unit":"DATASET","fields":["dataset_id","snapshot_id","format","episode_count"],"required":true}},"outputs":{"output":{"data_type":"pi.lerobot.dataset@1","unit":"DATASET","fields":["dataset_id","snapshot_id","format","episode_count"],"required":true}},"parameters_schema":{"type":"object","properties":{},"additionalProperties":false},"availability":"AVAILABLE","call_mode":"SYNC","description":"目录测试算子","protocol_version":"1","preview":"TABLE","source":"PLATFORM","category":"测试","endpoint":"private-origin-marker"}`)
	historical := json.RawMessage(`{"name":"旧算子","inputs":{},"outputs":{},"parameters_schema":{"type":"object","properties":{},"additionalProperties":false},"availability":"AVAILABLE","call_mode":"SYNC","description":"旧目录记录","protocol_version":"1","preview":"TABLE","source":"PERSONAL","category":"测试"}`)
	now := time.Now()
	versions := []entity.OperatorVersion{
		{Project: domain.WorkspaceID, OperatorID: "test.alpha", Version: "1", CreatedBy: &first.ID, Common: true, Public: body, CreatedAt: now},
		{Project: domain.WorkspaceID, OperatorID: "test.alpha", Version: "2", CreatedBy: &first.ID, Common: true, Public: body, CreatedAt: now.Add(time.Second)},
		{Project: domain.WorkspaceID, OperatorID: "test.alpha", Version: "3", CreatedBy: &first.ID, Common: true, Public: historical, CreatedAt: now.Add(2 * time.Second)},
		{Project: second.ID, OperatorID: "test.beta", Version: "1", CreatedBy: &second.ID, Common: true, Public: body, CreatedAt: now},
	}
	if err := db.WithContext(t.Context()).Create(&versions).Error; err != nil {
		t.Fatal(err)
	}
	for _, member := range []*http.Cookie{cookie, other} {
		shared := accountCall(routes, "GET", "/internal/operators", member, "", "")
		requireStatus(t, shared, http.StatusOK)
		assertOperators(t, shared.Body.String(), []string{"test.alpha", `"version":"2"`}, []string{"test.beta", "pi.dataset_read", `"version":"1"`})
	}
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/test.alpha/versions/1", other, "", ""), http.StatusOK)
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/test.alpha/versions/3", other, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/test.beta/versions/1", other, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/pi.dataset_read/versions/1", cookie, "", ""), http.StatusNotFound)
	builtin := accountCall(routes, "GET", "/internal/operators/canvas?q=pi.dataset_read", cookie, "", "")
	requireStatus(t, builtin, http.StatusOK)
	assertOperators(t, builtin.Body.String(), []string{"pi.dataset_read"}, []string{"test.beta"})
	canvas := "/internal/operators/canvas?q=test.alpha&limit=1"
	firstPage := accountCall(routes, "GET", canvas, cookie, "", "")
	requireStatus(t, firstPage, http.StatusOK)
	var page struct {
		Next string `json:"next_cursor"`
	}
	if err := json.Unmarshal(firstPage.Body.Bytes(), &page); err != nil || page.Next == "" {
		t.Fatal("画布目录应跨页返回同一算子的两个版本")
	}
	assertOperators(t, firstPage.Body.String(), []string{`"version":"1"`}, []string{`"version":"2"`})
	secondPage := accountCall(routes, "GET", canvas+"&cursor="+url.QueryEscape(page.Next), cookie, "", "")
	requireStatus(t, secondPage, http.StatusOK)
	assertOperators(t, secondPage.Body.String(), []string{`"version":"2"`}, []string{`"version":"1"`, "next_cursor"})
}

// assertOperators 检查目录范围和公开字段投影。
func assertOperators(t *testing.T, body string, present, absent []string) {
	t.Helper()
	for _, item := range present {
		if !strings.Contains(body, item) {
			t.Fatalf("目录缺少 %s", item)
		}
	}
	for _, item := range append(absent, "private-origin-marker") {
		if strings.Contains(body, item) {
			t.Fatalf("目录泄露了不可见字段或条目 %s", item)
		}
	}
}
