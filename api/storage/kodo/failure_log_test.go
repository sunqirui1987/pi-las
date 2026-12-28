// 本文件以本地替身触发存储故障，验证用于运行日志的安全诊断。
package kodo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestStorageFailureLog 区分空间区域查询、对象列举与查验，确保签名和上游正文不会写入日志。
func TestStorageFailureLog(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "fixture-private-upstream-message")
	}))
	t.Cleanup(server.Close)
	location := storage.Location{ConnectionID: "test-connection", Bucket: "fixture-private-bucket", Prefix: "fixture-private-prefix/"}
	grant := Connection{
		WorkspaceID: "workspace", Location: location, ListOrigin: server.URL, StatOrigin: server.URL,
		AccessKey: "fixture-private-access-key", SecretKey: "fixture-private-secret-key",
	}
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	_, _, err := client.List(t.Context(), grant.WorkspaceID, location, "fixture-private-marker")
	assertStorageFailureLog(t, err, "list", "upstream_status", http.StatusForbidden, server.URL)
	object := storage.Object{Key: location.Prefix + "fixture-private-object", Hash: "fingerprint", PutTime: 1, Size: 1}
	err = client.Verify(t.Context(), grant.WorkspaceID, location, object)
	assertStorageFailureLog(t, err, "stat", "upstream_status", http.StatusForbidden, server.URL)
	resolver := NewRegionResolver()
	resolver.http.Transport = s3TestTransport(func(_ *http.Request) (*http.Response, error) {
		return nil, &net.DNSError{Err: "fixture-private-resolver-error", Name: "fixture-private-host"}
	})
	_, err = resolver.Resolve(t.Context(), grant.AccessKey, location.Bucket)
	assertStorageFailureLog(t, err, "region_discovery", "dns", 0, server.URL)
	resolver.http.Transport = s3TestTransport(func(_ *http.Request) (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})
	_, err = resolver.Resolve(t.Context(), grant.AccessKey, location.Bucket)
	assertStorageFailureLog(t, err, "region_discovery", "timeout", 0, server.URL)
}

// assertStorageFailureLog 用相同的 JSON 日志器验证实际诊断，不输出错误链自身。
func assertStorageFailureLog(t *testing.T, err error, route, reason string, status int, privateURL string) {
	t.Helper()
	requireCode(t, err, "STORAGE_UNAVAILABLE")
	var output bytes.Buffer
	logging.New(&output).LogAttrs(t.Context(), slog.LevelError, "storage.fixture", logging.ErrorAttrs(err)...)
	for _, private := range []string{"fixture-private-", privateURL, "token="} {
		if strings.Contains(output.String(), private) {
			t.Fatal("存储诊断包含私有地址、签名或样本")
		}
	}
	var event struct {
		Failure struct {
			Component string `json:"component"`
			Operation string `json:"operation"`
			Route     string `json:"route"`
			Reason    string `json:"reason"`
			Status    int    `json:"upstream_status"`
		} `json:"failure"`
	}
	if err := json.Unmarshal(output.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	failure := event.Failure
	if failure.Component != "kodo" || failure.Operation == "" || failure.Route != route || failure.Reason != reason || failure.Status != status {
		t.Fatalf("存储诊断缺少故障来源：%+v", failure)
	}
}
