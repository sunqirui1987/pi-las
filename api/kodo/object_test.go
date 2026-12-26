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
)

// TestReadObjects 使用本地 TLS 验证目录列举、对象查验和下载签名，不访问真实七牛。
func TestReadObjects(t *testing.T) {
	const body = "test-record"
	location := Location{ConnectionID: "test", Bucket: "bucket", Prefix: "raw/"}
	object := Object{Key: "raw/样本.jsonl", Hash: "expected-etag", PutTime: 10, Size: int64(len(body))}
	var changed atomic.Bool
	var requests atomic.Int32
	grant := Connection{Project: "project", Location: location, AccessKey: "fixture-key", SecretKey: "fixture-secret"}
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
				writeFixtureJSON(t, w, objectPage{Items: []Object{object}, Marker: "next"})
				return
			}
			current := object
			if changed.Load() {
				current.PutTime++
			}
			writeFixtureJSON(t, w, current)
		case "/" + object.Key:
			query := r.URL.Query()
			signed := "https://" + r.Host + r.URL.EscapedPath() + "?e=" + query.Get("e")
			if query.Get("e") == "" || query.Get("token") != grant.credentials().Sign([]byte(signed)) || r.Header.Get("If-Match") != strconv.Quote(object.Hash) {
				t.Error("下载未绑定已查验对象和签名")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("ETag", strconv.Quote(object.Hash))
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
	grant.DownloadOrigin = server.URL
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	_, _, err := client.List(t.Context(), "other", location, "")
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	if requests.Load() != 0 {
		t.Fatal("越权请求不得访问远端")
	}
	items, marker, err := client.List(t.Context(), grant.Project, location, "page+2")
	if err != nil || len(items) != 1 || marker != "next" || items[0] != object {
		t.Fatal("列举未返回正确的对象修订或下一页")
	}
	if _, err := client.ReadSmall(t.Context(), grant.Project, location, object, 1); err == nil {
		t.Fatal("不应读取超过上限的对象")
	}
	data, err := client.ReadSmall(t.Context(), grant.Project, location, object, 1024)
	if err != nil || string(data) != body {
		t.Fatal("已授权的对象应按固定修订读取")
	}
	if err := client.CheckMedia(t.Context(), grant.Project, location, object); err != nil {
		t.Fatal(err)
	}
	changed.Store(true)
	requireCode(t, client.Verify(t.Context(), grant.Project, location, object), "INPUT_REVISION_CHANGED")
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
	location := Location{ConnectionID: "test", Bucket: "bucket", Prefix: "raw/"}
	grant := Connection{
		Project: "project", Location: location,
		ListOrigin: server.URL, StatOrigin: server.URL, DownloadOrigin: server.URL,
		AccessKey: "fixture-key", SecretKey: "fixture-secret",
	}
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	_, _, err := client.List(t.Context(), grant.Project, location, "")
	requireCode(t, err, "STORAGE_UNAVAILABLE")
	if followed.Load() {
		t.Fatal("不得跟随重定向")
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

// ReadLocations 仅返回属于当前测试项目的授权根。
func (g fixtureGrant) ReadLocations(_ context.Context, project string) ([]Location, error) {
	if project != g.grant.Project {
		return []Location{}, nil
	}
	return []Location{g.grant.Location}, nil
}

// ReadConnection 拒绝访问授权范围之外的数据。
func (g fixtureGrant) ReadConnection(_ context.Context, project string, location Location) (Connection, error) {
	if project != g.grant.Project || location.ConnectionID != g.grant.ConnectionID ||
		location.Bucket != g.grant.Bucket || !strings.HasPrefix(location.Prefix, g.grant.Prefix) {
		return Connection{}, NoReadRoute()
	}
	return g.grant, nil
}
