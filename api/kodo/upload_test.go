// 本文件验证快速交付的独立写授权和仅新增上传策略。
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

// TestPut 在本地 TLS 服务检查限定单个对象的表单和上传后修订查验。
func TestPut(t *testing.T) {
	loc := Location{ConnectionID: "local", Bucket: "samples", Prefix: "raw/"}
	obj := Object{Key: "raw/source/test", Hash: "fixture", Size: 3, PutTime: 1}
	grant := Connection{Project: "alpha", Location: loc, AccessKey: "fixture-key", SecretKey: "fixture-secret"}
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
	put := func(g Connection, key string) (Object, error) {
		client := NewClient(fixtureGrant{g})
		client.http.Transport = server.Client().Transport
		return client.Put(t.Context(), "alpha", loc, key, []byte("abc"))
	}
	_, err := put(grant, obj.Key)
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	enabled := grant
	enabled.AutomationRead = true
	_, err = put(enabled, "outside/key")
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	result, err := put(enabled, obj.Key)
	if err != nil || result != obj {
		t.Fatal("授权上传及查验未成功")
	}
	enabled.UploadOrigin = ""
	_, err = put(enabled, obj.Key)
	requireCode(t, err, "NO_ALLOWED_ROUTE")
}
