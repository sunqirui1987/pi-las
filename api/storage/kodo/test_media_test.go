// 本文件模拟 S3 上传，检查授权路径、读取签名和上游失败处理。
package kodo

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestUploadTestMedia 核对实际内容、条件写入、签名选路与不可重发的失败分支。
func TestUploadTestMedia(t *testing.T) {
	const clip = "fixture-private-media"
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
		{"http://media.example.test", 200, ""},
		{"https://lab.s3.cn-east-1.qiniucs.com", 200, ""},
		{"https://media.example.test", 403, "upload_rejected"},
		{"", 412, "upload_rejected"},
	} {
		grant.DownloadDomain = tc.domain
		client := NewClient(fixtureGrant{grant})
		var key string
		writes := 0
		client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
			writes++
			key = strings.TrimPrefix(r.URL.Path, "/lab/")
			if r.URL.Host != "s3.cn-east-1.qiniucs.com" || r.Method != http.MethodPut || r.ContentLength != int64(len(clip)) ||
				!strings.HasPrefix(key, "raw/_operator-tests/") || !strings.HasSuffix(key, ".mp4") ||
				r.Header.Get("If-None-Match") != "*" || r.Header.Get("Content-Type") != "video/mp4" ||
				!strings.Contains(r.Header.Get("Authorization"), "if-none-match") {
				t.Fatal("测试素材没有按独立 S3 端点签名并限制为只新增")
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != clip {
				t.Fatal("上传文件正文错误")
			}
			return s3TestResponse(tc.status, "fixture-private-upstream"), nil
		})
		media := storage.TestMedia{Format: "mp4", Size: int64(len(clip)), Body: strings.NewReader(clip)}
		address, err := client.UploadTestMedia(t.Context(), "workspace", root, media)
		if writes != 1 {
			t.Fatal("上传不可自动重试")
		}
		if tc.reason != "" {
			assertStorageFailureLog(t, err, "s3", tc.reason, tc.status, "s3.cn-east-1.qiniucs.com")
			continue
		}
		link, parseErr := url.Parse(address)
		if err != nil || parseErr != nil || link.Scheme != "https" || !strings.HasSuffix(link.Path, key) || strings.Contains(address, grant.SecretKey) {
			t.Fatal("未按原文件签发临时地址")
		}
		if link.Host != "s3.cn-east-1.qiniucs.com" || link.Query().Get("X-Amz-Expires") != "3600" || link.Query().Get("X-Amz-Signature") == "" {
			t.Fatal("外发地址没有使用 S3 端点或有效期错误")
		}
	}
}

// TestTestMediaIsolation 在同一录制根列举对象和目录时排除测试素材，仅有 HTTP 时禁止上传外发素材。
func TestTestMediaIsolation(t *testing.T) {
	root := storage.Location{ConnectionID: "recording", Bucket: "lab", Prefix: "raw/"}
	grant := Connection{
		WorkspaceID:    "workspace",
		Location:       root,
		Purpose:        storage.Recording,
		ListOrigin:     "https://list.example.test",
		DownloadDomain: "http://media.example.test",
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
