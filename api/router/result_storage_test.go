// 本文件以真实路由和 PostgreSQL 验证结果存储配置不会授予录制读取权限。
package router_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestResultStorageIsolation 覆盖配置校验、管理员权限、脱敏及录制用途隔离。
func TestResultStorageIsolation(t *testing.T) {
	routes, db, platform, first, _ := permissionsFixture(t)
	reader := loginKey(t, routes, first.Email, account.Member)
	const path = "/internal/admin/storage"
	const endpoint = "https://s3.cn-south-1.qiniucs.com"
	const payload = `{"purpose":"result","bucket":"fixture-space","prefix":"fixture-output/","s3_endpoint":"` + endpoint + `","download_domain":"","access_key":"result-test-ak","secret_key":"result-test-sk"}`

	requireStatus(t, accountCall(routes, "POST", path, reader, consoleOrigin, payload), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "POST", path, platform, "https://another.test", payload), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "POST", path, platform, consoleOrigin, strings.Replace(payload, endpoint, "", 1)), http.StatusBadRequest)
	requireStatus(t, accountCall(routes, "POST", path, platform, consoleOrigin, strings.Replace(payload, "result", "unknown", 1)), http.StatusBadRequest)
	withDownload := strings.Replace(payload, `"download_domain":""`, `"download_domain":"https://download.example.test"`, 1)
	requireStatus(t, accountCall(routes, "POST", path, platform, consoleOrigin, withDownload), http.StatusBadRequest)

	// 注入数据库故障校验日志关联和脱敏；约束释放后再用同一配置保存。
	if err := db.WithContext(t.Context()).Exec("ALTER TABLE pilas_kodo_connections ADD CONSTRAINT fixture_block_result CHECK (purpose <> 'result')").Error; err != nil {
		t.Fatal("无法建立存储保存失败夹具")
	}
	var logs bytes.Buffer
	request := httptest.NewRequest("POST", path, strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", consoleOrigin)
	request.Header.Set("Authorization", "Bearer "+platform)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request.WithContext(logging.WithLogger(request.Context(), logging.New(&logs))))
	requireStatus(t, response, http.StatusInternalServerError)
	requestID := response.Header().Get("X-Request-ID")
	for _, item := range []string{requestID, "创建存储授权", "23514", "server_error"} {
		if item == "" || !strings.Contains(logs.String(), item) {
			t.Fatal("失败日志缺少请求关联或安全诊断")
		}
	}
	assertResultStorageRedacted(t, logs.String())
	if err := db.WithContext(t.Context()).Exec("ALTER TABLE pilas_kodo_connections DROP CONSTRAINT fixture_block_result").Error; err != nil {
		t.Fatal("无法解除存储保存失败夹具")
	}
	requireStatus(t, accountCall(routes, "POST", path, platform, consoleOrigin, payload), http.StatusNoContent)
	listed := accountCall(routes, "GET", path, platform, "", "")
	requireStatus(t, listed, http.StatusOK)
	var grants []admin.Grant
	if err := json.Unmarshal(listed.Body.Bytes(), &grants); err != nil || len(grants) != 1 || grants[0].Purpose != storage.Result || grants[0].Disabled {
		t.Fatal("管理列表须显示唯一启用的结果存储")
	}
	if strings.Contains(listed.Body.String(), "result-test-") || strings.Contains(listed.Body.String(), endpoint) {
		t.Fatal("管理列表不得返回凭证和连接地址")
	}
	connectionPath := path + "/" + grants[0].ID
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, "", "result-test-ak", "result-test-sk")
	requireStatus(t, accountCall(routes, "GET", connectionPath, reader, "", ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "PATCH", connectionPath, reader, consoleOrigin, `{"disabled":true}`), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "PUT", connectionPath, platform, consoleOrigin, strings.Replace(payload, "result", "recording", 1)), http.StatusNotFound)

	var saved entity.KodoConnection
	err := db.WithContext(t.Context()).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, grants[0].ID).Take(&saved).Error
	if err != nil || len(saved.Credentials) == 0 || strings.Contains(string(saved.Credentials), "result-test-") {
		t.Fatal("结果存储凭证须以密文保存")
	}
	assertLocation(t, routes, "/internal/datasets/locations", reader, "")
	member := auth.WithIdentity(t.Context(), auth.Identity{Subject: first.ID, WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession})
	database := store.NewDatabase(db)
	repo, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	location := storage.Location{ConnectionID: saved.ID, Bucket: saved.Bucket, Prefix: saved.Prefix}
	_, err = repo.ReadConnection(member, domain.WorkspaceID, location)
	assertNoRecordingRoute(t, err)
	recordings := store.NewDatasetRepository(database)
	err = recordings.UpdateRecording(member, domain.WorkspaceID, "ds_fixture", dataset.RecordingEdit{Location: location})
	assertNoRecordingRoute(t, err)
}

// assertNoRecordingRoute 核对显式同用途授权失败，不能退回其他连接或业务错误。
func assertNoRecordingRoute(t *testing.T, err error) {
	t.Helper()
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "NO_ALLOWED_ROUTE" {
		t.Fatal("结果存储不能用作录制来源")
	}
}

// assertResultStorageRedacted 检查失败时的日志只含安全诊断。
func assertResultStorageRedacted(t *testing.T, records string) {
	t.Helper()
	for _, secret := range []string{"result-test-ak", "result-test-sk", "fixture-space", "fixture-output", "qiniucs.com"} {
		if strings.Contains(records, secret) {
			t.Fatal("存储保存失败日志包含私有输入")
		}
	}
}
