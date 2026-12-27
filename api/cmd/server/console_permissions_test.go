package main_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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

// TestKodoPermissionIsolation 验证管理员编辑凭证及共享录制源的读权限；七牛路由查询为模拟。
func TestKodoPermissionIsolation(t *testing.T) {
	routes, db, platform, first, second := permissionsFixture(t)
	reader := loginCookie(t, routes, first.Email, account.User)
	writer := loginCookie(t, routes, second.Email, account.User)
	alpha := "/internal/admin/storage"
	beta := usersPath + "/" + second.ID + "/storage"
	const endpoint = "https://samples.s3.cn-south-1.qiniucs.com"
	const downloadDomain = "http://download.example.test"
	payload := `{"bucket":"samples","prefix":"lab/","s3_endpoint":"` + endpoint + `","download_domain":"","access_key":"fake-key","secret_key":"fake-secret"}`
	mismatched := strings.Replace(payload, "samples.s3.", "other.s3.", 1)
	requireStatus(t, accountCall(routes, "POST", alpha, platform, consoleOrigin, mismatched), http.StatusBadRequest)
	requireStatus(t, accountCall(routes, "POST", alpha, platform, consoleOrigin, payload), http.StatusNoContent)
	listed := accountCall(routes, "GET", alpha, platform, "", "")
	requireStatus(t, listed, http.StatusOK)
	var connections []admin.Grant
	if err := json.Unmarshal(listed.Body.Bytes(), &connections); err != nil || len(connections) != 1 || connections[0].ID == "" {
		t.Fatal("管理区未返回连接标识")
	}
	if strings.Contains(listed.Body.String(), "access_key") || strings.Contains(listed.Body.String(), "secret_key") {
		t.Fatal("管理列表不应回显连接凭证")
	}
	id := connections[0].ID
	connectionPath := alpha + "/" + id
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, "", "fake-key", "fake-secret")
	updated := strings.NewReplacer(`"download_domain":""`, `"download_domain":"`+downloadDomain+`"`, "fake-key", "new-key", "fake-secret", "new-secret").Replace(payload)
	requireStatus(t, accountCall(routes, "PUT", connectionPath, platform, consoleOrigin, updated), http.StatusNoContent)
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, downloadDomain, "new-key", "new-secret")
	var saved entity.KodoConnection
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, id).Take(&saved).Error; err != nil {
		t.Fatal("无法验证存储凭证持久化")
	}
	if len(saved.Credentials) == 0 || strings.Contains(string(saved.Credentials), "new-key") || strings.Contains(string(saved.Credentials), "new-secret") {
		t.Fatal("存储凭证须以密文保存")
	}
	legacy := saved
	legacy.ID = "legacy-source"
	legacy.WorkspaceID = first.ID
	if err := db.WithContext(t.Context()).Create(&legacy).Error; err != nil {
		t.Fatal("无法建立旧个人目录夹具")
	}
	requireStatus(t, accountCall(routes, "GET", alpha+"/"+legacy.ID, platform, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "PUT", beta+"/"+id, platform, consoleOrigin, payload), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", alpha, reader, "", ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "GET", connectionPath, reader, "", ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "PUT", connectionPath, reader, consoleOrigin, updated), http.StatusForbidden)
	requireStatus(t, call(routes, "GET", connectionPath, publicToken, "", "", ""), http.StatusUnauthorized)
	locations := "/internal/datasets/locations"
	assertLocation(t, routes, locations, reader, id)
	assertLocation(t, routes, locations, writer, id)
	personal := accountCall(routes, "GET", "/internal/storage", reader, "", "")
	requireStatus(t, personal, http.StatusNotFound)
	repo, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	automation := auth.WithIdentity(t.Context(), auth.Identity{Subject: "client", WorkspaceID: domain.WorkspaceID, Kind: auth.ClientToken})
	location := kodo.Location{ConnectionID: id, Bucket: "samples", Prefix: "lab/sub/"}
	connection, err := repo.ReadConnection(automation, domain.WorkspaceID, location)
	if err != nil || connection.S3Endpoint != endpoint || connection.DownloadDomain != downloadDomain {
		t.Fatal("客户 API 的运行应能使用已保存的两项下载配置")
	}
	location.Prefix = "other/"
	if _, err := repo.ReadConnection(automation, domain.WorkspaceID, location); err == nil {
		t.Fatal("客户 API 不得读取已配置目录之外的录制")
	}
	location.Prefix = "lab/sub/"
	requireStatus(t, accountCall(routes, "PATCH", connectionPath, platform, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	assertLocation(t, routes, locations, reader, "")
	if _, err := repo.ReadConnection(automation, domain.WorkspaceID, location); err == nil {
		t.Fatal("停用目录后自动化读取应立即拒绝")
	}
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, downloadDomain, "new-key", "new-secret")
}

// assertKodoSettings 验证单条管理员回填响应与禁止缓存策略，不输出密钥值。
func assertKodoSettings(t *testing.T, response *httptest.ResponseRecorder, endpoint, downloadDomain, accessKey, secretKey string) {
	t.Helper()
	requireStatus(t, response, http.StatusOK)
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatal("凭证响应须限制在同源且不能缓存")
	}
	var values map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &values); err != nil || len(values) != 4 || values["s3_endpoint"] != endpoint || values["download_domain"] != downloadDomain || values["access_key"] != accessKey || values["secret_key"] != secretKey {
		t.Fatal("管理区未回填已保存的连接配置")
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
	routes, _, _, first, second := permissionsFixture(t)
	cookie := loginCookie(t, routes, first.Email, account.User)
	other := loginCookie(t, routes, second.Email, account.User)
	for _, member := range []*http.Cookie{cookie, other} {
		shared := accountCall(routes, "GET", "/internal/operators", member, "", "")
		requireStatus(t, shared, http.StatusOK)
		assertOperators(t, shared.Body.String(), []string{"las_embodied_caption"}, []string{"pi.dataset_read", "base_url", "api_key"})
	}
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/las_embodied_caption/versions/v1", other, "", ""), http.StatusOK)
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/las_embodied_caption/versions/1", other, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", "/internal/operators/test.alpha/versions/1", other, "", ""), http.StatusNotFound)
	canvas := "/internal/operators/canvas?limit=1"
	firstPage := accountCall(routes, "GET", canvas, cookie, "", "")
	requireStatus(t, firstPage, http.StatusOK)
	var page struct {
		Next string `json:"next_cursor"`
	}
	if err := json.Unmarshal(firstPage.Body.Bytes(), &page); err != nil || page.Next == "" {
		t.Fatal("画布目录应分页返回算子和数据集输入")
	}
	assertOperators(t, firstPage.Body.String(), []string{"las_embodied_caption"}, []string{"pi.dataset_read"})
	secondPage := accountCall(routes, "GET", canvas+"&cursor="+url.QueryEscape(page.Next), cookie, "", "")
	requireStatus(t, secondPage, http.StatusOK)
	assertOperators(t, secondPage.Body.String(), []string{"pi.dataset_read"}, []string{"las_embodied_caption", "next_cursor"})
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
