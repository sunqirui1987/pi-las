// 本文件模拟七牛区域发现、只新增表单及写后修订读取，不发出真实请求。
package kodo

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestSampleUpload 核验上传作用域、不可覆盖策略、服务拒绝和回执不一致时的脱敏诊断。
func TestSampleUpload(t *testing.T) {
	root := storage.Location{ConnectionID: "source", Bucket: "lab", Prefix: "raw/"}
	object := storage.Object{Key: "raw/test_data/episodes/demo/info.json", Hash: "expected", Size: 4}
	grant := Connection{
		WorkspaceID: "workspace",
		Location:    root,
		Purpose:     storage.Recording,
		StatOrigin:  "https://stat.example.com",
		AccessKey:   "fixture-private-ak",
		SecretKey:   "fixture-private-sk",
	}
	for _, failure := range []struct {
		reason string
		status int
	}{
		{"", 0},
		{"upload_rejected", 403},
		{"invalid_upload_receipt", 200},
		{"revision_mismatch", 0},
	} {
		client := NewClient(fixtureGrant{grant})
		writes := 0
		reads := 0
		client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Host {
			case "uc.qiniuapi.com":
				return s3TestResponse(200, `{"hosts":[{"rsf":{"domains":["list.example.com"]},"rs":{"domains":["stat.example.com"]},"up":{"domains":["up.example.com"]}}]}`), nil
			case "stat.example.com":
				reads++
				if failure.reason == "revision_mismatch" {
					return s3TestResponse(200, `{"fsize":4,"putTime":1,"hash":"different"}`), nil
				}
				return s3TestResponse(200, `{"fsize":4,"putTime":1,"hash":"expected"}`), nil
			case "up.example.com":
				writes++
				if err := r.ParseMultipartForm(4096); err != nil {
					t.Fatal(err)
				}
				token := strings.Split(r.FormValue("token"), ":")
				if len(token) != 3 || r.FormValue("key") != object.Key {
					t.Fatal("上传键或凭证无效")
				}
				policyBody, err := base64.URLEncoding.DecodeString(token[2])
				var policy testMediaPolicy
				if err != nil || json.Unmarshal(policyBody, &policy) != nil || policy.InsertOnly != 1 ||
					policy.Scope != "lab:"+object.Key || policy.MinSize != 4 || policy.MaxSize != 4 {
					t.Fatal("授权必须限制为只新增指定对象和长度")
				}
				if failure.reason == "upload_rejected" {
					return s3TestResponse(403, "fixture-private-response"), nil
				}
				hash := object.Hash
				if failure.reason == "invalid_upload_receipt" {
					hash = "fixture-private-wrong"
				}
				return s3TestResponse(200, `{"key":"`+object.Key+`","hash":"`+hash+`"}`), nil
			default:
				t.Fatal("上传访问了未知地址")
				return nil, nil
			}
		})
		err := client.UploadSample(t.Context(), grant.WorkspaceID, root, object, []byte("demo"))
		if writes != 1 {
			t.Fatal("上传不得自动重试")
		}
		if failure.reason != "" {
			assertStorageFailureLog(t, err, "native", failure.reason, failure.status, "up.example.com")
		} else if err != nil || reads != 1 {
			t.Fatalf("上传必须核对真实修订：%v", err)
		}
	}
}

// TestSampleScope 在网络请求前拒绝错误工作台、非录制授权和非样例路径。
func TestSampleScope(t *testing.T) {
	root := storage.Location{ConnectionID: "source", Bucket: "lab", Prefix: "raw/"}
	object := storage.Object{Key: "raw/test_data/clips/demo/info.json", Hash: "expected", Size: 4}
	grant := Connection{WorkspaceID: "workspace", Location: root, Purpose: storage.Recording}
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = s3TestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("非法目标不能触发网络请求")
		return nil, nil
	})
	requireCode(t, client.UploadSample(t.Context(), "other", root, object, []byte("demo")), "NO_ALLOWED_ROUTE")
	for _, key := range []string{"raw/original.json", "raw/test_data/workflows.json", "raw/test_data/clips/../a.json", "raw/test_data/clips/run.sh"} {
		bad := object
		bad.Key = key
		requireCode(t, client.UploadSample(t.Context(), "workspace", root, bad, []byte("demo")), "INVALID_INPUT")
	}
	grant.Purpose = ""
	client.grants = fixtureGrant{grant}
	requireCode(t, client.UploadSample(t.Context(), "workspace", root, object, []byte("demo")), "NO_ALLOWED_ROUTE")
}
