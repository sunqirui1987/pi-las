// 本文件模拟区域发现和上传，检查授权路径、读取签名和上游失败处理。
package kodo

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestUploadTestMedia 核对实际表单、单键策略、签名选路与不可重发的失败分支。
func TestUploadTestMedia(t *testing.T) {
	const clip = "fixture-private-media"
	const region = `{"hosts":[{"rsf":{"domains":["rsf.example.com"]},"rs":{"domains":["rs.example.com"]},"up":{"domains":["up.example.com"]}}]}`
	root := storage.Location{ConnectionID: "source", Bucket: "lab", Prefix: "raw/"}
	grant := Connection{
		WorkspaceID: "workspace",
		Location:    root,
		Purpose:     storage.Recording,
		S3Endpoint:  "https://s3.cn-east-1.qiniucs.com",
		AccessKey:   "fixture-private-ak",
		SecretKey:   "fixture-private-sk",
	}
	for _, tc := range []struct {
		domain string
		status int
		reason string
	}{
		{"", 200, ""},
		{"https://media.example.test", 200, ""},
		{"https://media.example.test", 403, "upload_rejected"},
		{"", 200, "invalid_upload_receipt"},
	} {
		grant.DownloadDomain = tc.domain
		client := NewClient(fixtureGrant{grant})
		var key string
		writes := 0
		client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "uc.qiniuapi.com" {
				return s3TestResponse(200, region), nil
			}
			writes++
			if r.URL.String() != "https://up.example.com/" || r.Method != "POST" || r.ContentLength <= int64(len(clip)) {
				t.Fatal("上传目标或大小错误")
			}
			if err := r.ParseMultipartForm(4096); err != nil {
				t.Fatal(err)
			}
			key = r.FormValue("key")
			token := strings.Split(r.FormValue("token"), ":")
			if len(token) != 3 || !strings.HasPrefix(key, "raw/_operator-tests/") || !strings.HasSuffix(key, ".mp4") {
				t.Fatal("对象范围错误")
			}
			var policy testMediaPolicy
			raw, err := base64.URLEncoding.DecodeString(token[2])
			if err != nil || json.Unmarshal(raw, &policy) != nil || policy.Scope != "lab:"+key || policy.InsertOnly != 1 || policy.MaxSize != int64(len(clip)) {
				t.Fatal("上传策略未限定本次对象")
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			body, err := io.ReadAll(file)
			if err != nil || string(body) != clip {
				t.Fatal("上传文件正文错误")
			}
			if tc.reason != "" {
				return s3TestResponse(tc.status, "fixture-private-upstream"), nil
			}
			return s3TestResponse(200, `{"key":"`+key+`","hash":"object-hash"}`), nil
		})
		media := storage.TestMedia{Format: "mp4", Size: int64(len(clip)), Body: strings.NewReader(clip)}
		address, err := client.UploadTestMedia(t.Context(), "workspace", root, media)
		if writes != 1 {
			t.Fatal("上传不可自动重试")
		}
		if tc.reason != "" {
			assertStorageFailureLog(t, err, "native", tc.reason, tc.status, "up.example.com")
			continue
		}
		link, parseErr := url.Parse(address)
		if err != nil || parseErr != nil || link.Scheme != "https" || !strings.HasSuffix(link.Path, key) || strings.Contains(address, grant.SecretKey) {
			t.Fatal("未按原文件签发临时地址")
		}
		if tc.domain != "" && (link.Host != "media.example.test" || link.Query().Get("token") == "") {
			t.Fatal("没有优先使用原生下载签名")
		}
		if tc.domain == "" && (link.Query().Get("X-Amz-Expires") != "3600" || link.Query().Get("X-Amz-Signature") == "") {
			t.Fatal("S3 签名或有效期错误")
		}
	}
}

// TestTestMediaIsolation 在同一录制根列举对象和目录时排除测试素材，停用原生 HTTPS 时不使用备用链路。
func TestTestMediaIsolation(t *testing.T) {
	root := storage.Location{ConnectionID: "recording", Bucket: "lab", Prefix: "raw/"}
	grant := Connection{
		WorkspaceID:    "workspace",
		Location:       root,
		Purpose:        storage.Recording,
		ListOrigin:     "https://list.example.test",
		DownloadDomain: "http://media.example.test",
		S3Endpoint:     "https://s3.cn-east-1.qiniucs.com",
		AccessKey:      "fixture",
		SecretKey:      "fixture",
	}
	client := NewClient(fixtureGrant{grant})
	client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "list.example.test" {
			t.Fatal("不安全或越界的写入不得访问七牛")
		}
		return s3TestResponse(200, `{"commonPrefixes":["raw/_operator-tests/","raw/robot/"],"items":[{"key":"raw/_operator-tests/test.mp4"},{"key":"raw/robot/meta/info.json"}]}`), nil
	})
	page, err := client.ListDirectories(t.Context(), grant.WorkspaceID, root, "")
	if err != nil || len(page.Prefixes) != 1 || page.Prefixes[0] != "raw/robot/" {
		t.Fatal("测试目录干扰录制选择")
	}
	objects, _, err := client.List(t.Context(), grant.WorkspaceID, root, "")
	if err != nil || len(objects) != 1 || objects[0].Key != "raw/robot/meta/info.json" {
		t.Fatal("测试对象干扰录制修订")
	}
	media := storage.TestMedia{Format: "mp4", Size: 4, Body: strings.NewReader("test")}
	_, err = client.UploadTestMedia(t.Context(), grant.WorkspaceID, root, media)
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	_, err = client.UploadTestMedia(t.Context(), "outside", root, media)
	requireCode(t, err, "NO_ALLOWED_ROUTE")
	root.Prefix += "robot/"
	_, err = client.UploadTestMedia(t.Context(), grant.WorkspaceID, root, media)
	requireCode(t, err, "NO_ALLOWED_ROUTE")
}
