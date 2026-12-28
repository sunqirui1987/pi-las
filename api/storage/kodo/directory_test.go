// 本文件使用本地 TLS 验证七牛逐层列举协议和前缀边界。
package kodo

import (
	"github.com/sunqirui1987/pi-las/api/storage"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// TestListDirectories 验证签名列举、分页、越界拒绝及目录键筛选。
func TestListDirectories(t *testing.T) {
	location := storage.Location{ConnectionID: "source", Bucket: "bucket", Prefix: "raw/"}
	grant := Connection{WorkspaceID: "workspace", Location: location, AccessKey: "fixture", SecretKey: "fixture"}
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		query := r.URL.Query()
		signature, err := grant.credentials().SignRequestV2(r)
		if err != nil || r.Header.Get("Authorization") != "Qiniu "+signature || r.URL.Path != "/list" || query.Get("bucket") != location.Bucket || query.Get("prefix") != location.Prefix || query.Get("limit") != "100" || query.Get("delimiter") != "/" {
			t.Error("目录列举未正确传递签名、范围或分隔符")
		}
		switch query.Get("marker") {
		case "":
			writeFixtureJSON(t, w, map[string]any{"commonPrefixes": []string{"raw/录制/", "raw/../"}, "marker": "next+page"})
		case "next+page":
			writeFixtureJSON(t, w, map[string]any{"commonPrefixes": []string{"raw/其他/"}})
		default:
			writeFixtureJSON(t, w, map[string]any{"commonPrefixes": []string{"outside/"}})
		}
	}))
	defer server.Close()
	grant.ListOrigin = server.URL
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	denied := location
	denied.Prefix = "outside/"
	_, err := client.ListDirectories(t.Context(), grant.WorkspaceID, denied, "")
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	if calls.Load() != 0 {
		t.Fatal("越权目录不应触发七牛请求")
	}
	page, err := client.ListDirectories(t.Context(), grant.WorkspaceID, location, "")
	if err != nil || page.Marker != "next+page" || len(page.Prefixes) != 1 || page.Prefixes[0] != "raw/录制/" {
		t.Fatalf("目录首屏或游标错误：%v", err)
	}
	page, err = client.ListDirectories(t.Context(), grant.WorkspaceID, location, page.Marker)
	if err != nil || page.Marker != "" || len(page.Prefixes) != 1 || page.Prefixes[0] != "raw/其他/" {
		t.Fatalf("目录第二页错误：%v", err)
	}
	_, err = client.ListDirectories(t.Context(), grant.WorkspaceID, location, "invalid-response")
	requireCode(t, err, "STORAGE_UNAVAILABLE")
}
