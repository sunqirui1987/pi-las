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
	object := storage.Object{Key: "raw/样本.jsonl", Hash: kodoContentETag([]byte(body)), PutTime: 10, Size: int64(len(body))}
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
		case "/bucket/" + object.Key:
			if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.URL.RawQuery != "" {
				t.Fatal("后台读取必须使用 S3 签名")
			}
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
	client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "s3.cn-south-1.qiniucs.com" {
			r = r.Clone(r.Context())
			r.URL.Host = strings.TrimPrefix(server.URL, "https://")
		}
		return server.Client().Transport.RoundTrip(r)
	})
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

// TestAccessDomainIsolation 检查访问域名不能接收后台读取或重试请求。
func TestAccessDomainIsolation(t *testing.T) {
	location := storage.Location{ConnectionID: "test", Bucket: "samples", Prefix: "raw/"}
	grant := Connection{
		WorkspaceID: "workspace",
		Location:    location,
		S3Endpoint:  "https://s3.cn-south-1.qiniucs.com",
		AccessKey:   "fixture-ak",
		SecretKey:   "fixture-secret",
	}
	for _, origin := range []string{"http://media.example.test", "https://example.org", "https://other.s3.cn-east-1.qiniucs.com"} {
		grant.DownloadDomain = origin
		client := NewClient(fixtureGrant{grant})
		calls := 0
		client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Host != "s3.cn-south-1.qiniucs.com" {
				t.Fatal("后台请求访问了浏览器域名")
			}
			assertS3Request(t, r, "/samples/raw/test.mp4")
			return s3TestResponse(503, "fixture-private-response"), nil
		})
		_, _, _, err := client.download(t.Context(), grant.WorkspaceID, location, storage.Object{Key: "raw/test.mp4"}, http.MethodGet)
		assertStorageFailureLog(t, err, "s3", "upstream_status", 503, origin)
		if calls != 1 {
			t.Fatal("S3 失败不得更换域名或补发")
		}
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
