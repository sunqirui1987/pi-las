// 本文件使用本地存储夹具验证签名读取与对象修订，不发送真实云端请求。
package kodo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestReadObjects 使用本地 TLS 验证目录列举、对象查验和下载签名，不访问真实七牛。
func TestReadObjects(t *testing.T) {
	const body = "test-record-header-and-data"
	location := storage.Location{ConnectionID: "test", Bucket: "bucket", Prefix: "raw/"}
	object := storage.Object{Key: "raw/样本.jsonl", Hash: "expected-etag", PutTime: 10, Size: int64(len(body))}
	var changed atomic.Bool
	var requests atomic.Int32
	grant := Connection{WorkspaceID: "other-workspace", Location: location, AccessKey: "fixture-key", SecretKey: "fixture-secret"}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		entry := base64.URLEncoding.EncodeToString([]byte(location.Bucket + ":" + object.Key))
		switch r.URL.Path {
		case "/list", "/stat/" + entry:
			signature, err := grant.credentials().SignRequestV2(r)
			if err != nil || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Qiniu "+signature {
				t.Error("管理请求未按七牛 GET 请求签名")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if r.URL.Path == "/list" {
				query := r.URL.Query()
				if query.Get("prefix") != location.Prefix || query.Get("bucket") != location.Bucket || query.Get("marker") != "page+2" {
					t.Error("列举没有保留目录范围与分页标记")
				}
				writeFixtureJSON(t, w, objectPage{Items: []objectMetadata{objectMetadata(object)}, Marker: "next"})
				return
			}
			current := object
			if changed.Load() {
				current.PutTime++
			}
			writeFixtureJSON(t, w, objectMetadata(current))
		case "/" + object.Key:
			query := r.URL.Query()
			signed := "https://" + r.Host + r.URL.EscapedPath() + "?e=" + query.Get("e")
			if query.Get("e") == "" || query.Get("token") != grant.credentials().Sign([]byte(signed)) || r.Header.Get("If-Match") != strconv.Quote(object.Hash) {
				t.Error("下载未绑定已查验对象和签名")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("ETag", strconv.Quote(object.Hash))
			if r.Header.Get("Range") == "bytes=0-15" {
				w.Header().Set("Content-Range", "bytes 0-15/"+strconv.Itoa(len(body)))
				w.Header().Set("Content-Length", "16")
				w.WriteHeader(http.StatusPartialContent)
				if _, err := io.WriteString(w, body[:16]); err != nil {
					t.Error("分段读取测试对象失败")
				}
				return
			}
			w.Header().Set("Content-Length", strconv.FormatInt(object.Size, 10))
			if r.Method == http.MethodGet {
				if _, err := io.WriteString(w, body); err != nil {
					t.Error("写入测试对象失败")
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	grant.ListOrigin = server.URL
	grant.StatOrigin = server.URL
	grant.DownloadDomain = server.URL
	grant.S3Endpoint = "https://s3.cn-south-1.qiniucs.com"
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	_, _, err := client.List(t.Context(), "other", location, "")
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	if requests.Load() != 0 {
		t.Fatal("越权请求不得访问远端")
	}
	items, marker, err := client.List(t.Context(), grant.WorkspaceID, location, "page+2")
	if err != nil || len(items) != 1 || marker != "next" || items[0] != object {
		t.Fatal("列举未返回正确的对象修订或下一页")
	}
	if _, err := client.ReadSmall(t.Context(), grant.WorkspaceID, location, object, 1); err == nil {
		t.Fatal("不应读取超过上限的对象")
	}
	data, err := client.ReadSmall(t.Context(), grant.WorkspaceID, location, object, 1024)
	if err != nil || string(data) != body {
		t.Fatal("已授权的对象应按固定修订读取")
	}
	header, err := client.ReadRange(t.Context(), grant.WorkspaceID, location, object, 0, 16)
	if err != nil || string(header) != body[:16] {
		t.Fatal("按固定修订读取容器签名失败")
	}
	if err := client.CheckMedia(t.Context(), grant.WorkspaceID, location, object); err != nil {
		t.Fatal(err)
	}
	changed.Store(true)
	requireCode(t, client.Verify(t.Context(), grant.WorkspaceID, location, object), "INPUT_REVISION_CHANGED")
}

// TestNativeHTTPDownload 验证明文下载使用显式配置的 HTTP 原点签名，且不会改用已配置的 S3 端点。
func TestNativeHTTPDownload(t *testing.T) {
	location := storage.Location{ConnectionID: "test", Bucket: "bucket", Prefix: "raw/"}
	object := storage.Object{Key: "raw/样本.jsonl", Hash: "expected-etag"}
	grant := Connection{
		WorkspaceID: "workspace", Location: location,
		S3Endpoint: "https://s3.cn-south-1.qiniucs.com",
		AccessKey:  "fixture-key", SecretKey: "fixture-secret",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		signed := "http://" + r.Host + r.URL.EscapedPath() + "?e=" + query.Get("e")
		if r.TLS != nil || r.URL.Path != "/"+object.Key || query.Get("e") == "" ||
			query.Get("token") != grant.credentials().Sign([]byte(signed)) || r.Header.Get("If-Match") != strconv.Quote(object.Hash) {
			t.Error("HTTP 下载未按配置的协议对固定对象签名")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("ETag", strconv.Quote(object.Hash))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	grant.DownloadDomain = server.URL
	client := NewClient(fixtureGrant{grant})
	response, _, route, err := client.download(t.Context(), grant.WorkspaceID, location, object, http.MethodGet)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if route != "native_http" {
		t.Fatal("显式配置的下载域名应使用七牛原生下载")
	}
}

// TestListRejectsRedirect 验证管理签名不会经重定向发送到新地址。
func TestListRejectsRedirect(t *testing.T) {
	var followed atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			followed.Store(true)
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusFound)
	}))
	t.Cleanup(server.Close)
	location := storage.Location{ConnectionID: "test", Bucket: "bucket", Prefix: "raw/"}
	grant := Connection{
		WorkspaceID: "other-workspace", Location: location,
		ListOrigin: server.URL, StatOrigin: server.URL, DownloadDomain: server.URL,
		AccessKey: "fixture-key", SecretKey: "fixture-secret",
	}
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	_, _, err := client.List(t.Context(), grant.WorkspaceID, location, "")
	requireCode(t, err, "STORAGE_UNAVAILABLE")
	if followed.Load() {
		t.Fatal("不得跟随重定向")
	}
}

// TestDownloadTLSFailure 验证下载域名证书失败时不切换到 S3，且诊断不包含签名 URL。
func TestDownloadTLSFailure(t *testing.T) {
	var downloaded atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		downloaded.Store(true)
	}))
	t.Cleanup(server.Close)
	location := storage.Location{ConnectionID: "test", Bucket: "bucket", Prefix: "result/"}
	grant := Connection{
		WorkspaceID:    "other-workspace",
		Location:       location,
		S3Endpoint:     "https://s3.cn-south-1.qiniucs.com",
		DownloadDomain: server.URL,
		AccessKey:      "fixture-key",
		SecretKey:      "fixture-secret",
	}
	client := NewClient(fixtureGrant{grant})
	transport := client.http.Transport
	client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "s3.cn-south-1.qiniucs.com" {
			t.Fatal("下载域名失败时不得改用 S3 端点")
		}
		return transport.RoundTrip(r)
	})
	object := storage.Object{Key: "result/mock-private-record", Hash: "expected-etag", PutTime: 10, Size: 1}
	_, _, _, err := client.download(t.Context(), grant.WorkspaceID, location, object, http.MethodGet)
	assertStorageFailureLog(t, err, "native_https", "tls_certificate", 0, server.URL)
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Field != "download_domain" {
		t.Fatal("证书诊断应定位到实际使用的下载域名")
	}
	message := err.Error()
	if !strings.Contains(message, "HTTPS 证书校验失败") {
		t.Fatal("回执未定位到结果下载地址的证书问题")
	}
	for _, private := range []string{server.URL, "mock-private-record", "fixture-key", "fixture-secret", "token="} {
		if strings.Contains(message, private) {
			t.Fatal("证书诊断包含私有下载信息")
		}
	}
	if downloaded.Load() {
		t.Fatal("证书不可信时不得发送下载请求")
	}
	client.http.Transport = server.Client().Transport
	response, _, _, err := client.download(t.Context(), grant.WorkspaceID, location, object, http.MethodGet)
	if response != nil {
		response.Body.Close()
	}
	requireCode(t, err, "INPUT_REVISION_CHANGED")
	if !downloaded.Load() {
		t.Fatal("受信证书应能发出请求，修订校验仍应生效")
	}
}

// writeFixtureJSON 写入模拟存储响应，并在测试中检查传输失败。
func writeFixtureJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Error("写入模拟存储响应失败")
	}
}

// requireCode 核对安全错误分类，不报告原始存储响应。
func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != code {
		t.Fatalf("预期错误分类 %s，实际 %v", code, err)
	}
}

// fixtureGrant 是模拟 TLS 存储服务的目录授权。
type fixtureGrant struct{ grant Connection }

// ReadLocations 仅返回属于当前测试工作台的授权根。
func (g fixtureGrant) ReadLocations(_ context.Context, workspaceID string) ([]storage.Location, error) {
	if workspaceID != g.grant.WorkspaceID {
		return []storage.Location{}, nil
	}
	return []storage.Location{g.grant.Location}, nil
}

// ReadConnection 拒绝访问授权范围之外的数据。
func (g fixtureGrant) ReadConnection(_ context.Context, workspaceID string, location storage.Location) (Connection, error) {
	if workspaceID != g.grant.WorkspaceID || location.ConnectionID != g.grant.ConnectionID ||
		location.Bucket != g.grant.Bucket || !strings.HasPrefix(location.Prefix, g.grant.Prefix) {
		return Connection{}, storage.NoReadRoute()
	}
	return g.grant, nil
}
