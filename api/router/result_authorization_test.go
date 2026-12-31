// 本文件验证结果根的公开字段、工作台范围和采集结束时的授权回收。
package router_test

import (
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestResultAuthorization 从真实设备上报切换录制状态，逐次复核同一设备的结果授权。
func TestResultAuthorization(t *testing.T) {
	db := newMemberTestDatabase(t)
	grants, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	const workspace = domain.WorkspaceID
	root := storage.Location{ConnectionID: "out", Bucket: "samples", Prefix: "results/"}
	grant := kodo.Connection{
		WorkspaceID: workspace,
		Location:    root,
		Purpose:     storage.Result,
		S3Endpoint:  "https://s3.cn-south-1.qiniucs.com",
		AccessKey:   "fixture-ak",
		SecretKey:   "fixture-sk",
	}
	if err := grants.Save(t.Context(), grant, true); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, nil)
	res := call(routes, "GET", consoleDatasets+"/result-targets", consoleToken, "", "", "")
	targets := workflowResponse[struct {
		Items []storage.Location `json:"items"`
	}](t, res, 200)
	if len(targets.Items) != 1 || targets.Items[0] != root || strings.Contains(res.Body.String(), "fixture-") {
		t.Fatal("结果根投影错误或暴露了凭证")
	}
	if _, err := grants.ResultConnection(t.Context(), workspace, root); err == nil {
		t.Fatal("未认证请求获得结果授权")
	}
	token := publicToken
	form := `{"name":"测力","api_key_id":"client"}`
	created := call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "create", form)
	item := workflowResponse[capture.Summary](t, created, 201)
	device := auth.WithIdentity(t.Context(), auth.Identity{
		Subject:     item.ID,
		WorkspaceID: workspace,
		Kind:        auth.Device,
		DeviceKeyID: "client",
	})
	if _, err := grants.ResultConnection(device, workspace, root); err == nil {
		t.Fatal("等待中的设备获得结果授权")
	}
	requireStatus(t, call(routes, "POST", devicePath+item.ID, token, "", "begin", beginForce), 201)
	granted, err := grants.ResultConnection(device, workspace, root)
	if err != nil || granted.AllowedPrefix != storage.CapturePrefix(item.ID) || granted.SecretKey != grant.SecretKey {
		t.Fatal("设备没有获得本次录制专属的结果目录")
	}
	changed := root
	changed.Prefix = "other/"
	if _, err := grants.ResultConnection(device, workspace, changed); err == nil {
		t.Fatal("设备可替换授权根")
	}
	if _, err := grants.ResultConnection(device, "other", root); err == nil {
		t.Fatal("设备可跨工作台获取授权")
	}
	requireStatus(t, call(routes, "POST", devicePath+item.ID, token, "", "abort", `{"op":"abort","capture_id":"trial-008","reason":"OPERATOR_CANCELLED"}`), 200)
	if _, err := grants.ResultConnection(device, workspace, root); err == nil {
		t.Fatal("终止后设备仍可使用旧授权")
	}
}
