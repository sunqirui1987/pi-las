// 本文件验证结果对象的单键仅新增策略。
package kodo

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestPutResultObject 在本地 TLS 服务检查限定单个对象的表单和上传后修订查验。
func TestPutResultObject(t *testing.T) {
	loc := Location{ConnectionID: "local", Bucket: "samples", Prefix: "raw/"}
	obj := Object{Key: "raw/source/test", Hash: "fixture", Size: 3, PutTime: 1}
	grant := Connection{WorkspaceID: "alpha", Location: loc, AccessKey: "fixture-key", SecretKey: "fixture-secret"}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/stat/") {
			writeFixtureJSON(t, w, obj)
			return
		}
		if r.Method != http.MethodPost || r.FormValue("key") != obj.Key {
			t.Error("缺少受限对象键")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		token := r.FormValue("token")
		parts := strings.Split(token, ":")
		if len(parts) != 3 {
			t.Error("上传表单缺少授权")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		data, err := base64.URLEncoding.DecodeString(parts[2])
		var policy uploadPolicy
		if err != nil || json.Unmarshal(data, &policy) != nil || grant.credentials().SignWithData(data) != token {
			t.Error("上传策略签名不匹配")
		}
		if policy.Scope != loc.Bucket+":"+obj.Key || policy.InsertOnly != 1 || policy.Limit != 3 || policy.Deadline <= time.Now().Unix() {
			t.Error("授权必须限制键、大小、过期时间和禁止覆盖")
		}
		writeFixtureJSON(t, w, obj)
	}))
	t.Cleanup(server.Close)
	grant.StatOrigin = server.URL
	grant.UploadOrigin = server.URL
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = server.Client().Transport
	result, err := client.putObject(t.Context(), grant, loc.Bucket, obj.Key, []byte("abc"))
	if err != nil || result != obj {
		t.Fatal("授权上传及查验未成功")
	}
}
