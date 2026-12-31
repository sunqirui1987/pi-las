// 本文件使用本地传输替身验证区域查询、对象固定和交付回读，不访问七牛。
package kodo

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestRegionDiscovery 只取主区域完整路由，错误页、空结果和缺失域名均不能降级。
func TestRegionDiscovery(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		valid  bool
	}{
		{0, "", false},
		{403, "private", false},
		{200, "invalid", false},
		{200, `{"hosts":[]}`, false},
		{200, `{"hosts":[{"rs":{"domains":["rs.example.com/path"]}}]}`, false},
		{200, `{"hosts":[{"rsf":{"domains":["rsf.example.com","backup.example.com"]},"rs":{"domains":["rs.example.com"]}}]}`, true},
	} {
		resolver := NewRegionResolver()
		resolver.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Query().Get("ak") != "fixture+key" || r.URL.Query().Get("bucket") != "lab" {
				t.Fatal("区域查询参数错误")
			}
			if tc.status == 0 {
				return nil, io.EOF
			}
			return s3TestResponse(tc.status, tc.body), nil
		})
		routes, err := resolver.Resolve(t.Context(), "fixture+key", "lab")
		if (err == nil) != tc.valid {
			t.Errorf("区域查询判定错误 %d", tc.status)
		}
		if tc.valid && (routes.List != "https://rsf.example.com" || routes.Stat != "https://rs.example.com") {
			t.Error("首选域名不匹配")
		}
		if err != nil && strings.Contains(err.Error(), "fixture") {
			t.Fatal("错误泄露请求内容")
		}
	}
}

// TestPinnedMedia 检查固定修订所需字段、跨工作台隔离以及不同下载失败时的行为。
func TestPinnedMedia(t *testing.T) {
	root := storage.Location{ConnectionID: "source", Bucket: "recordings", Prefix: "raw/"}
	grant := Connection{
		WorkspaceID:    "lab",
		Location:       root,
		StatOrigin:     "https://stat.example.com",
		DownloadDomain: "https://media.example.com",
		S3Endpoint:     "https://s3.cn-east-1.qiniucs.com",
		AccessKey:      "sample",
		SecretKey:      "local",
	}
	client := NewClient(fixtureGrant{grant})
	const key = "raw/clip.mp4"
	const stat = `{"hash":"v1","putTime":17,"fsize":4}`
	response := stat
	var downloadErr error
	status := 200
	client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "stat.example.com" {
			return s3TestResponse(200, response), nil
		}
		if downloadErr != nil {
			return nil, downloadErr
		}
		resp := s3TestResponse(status, "abc")
		resp.Header = make(http.Header)
		resp.Header.Set("ETag", "v1")
		resp.ContentLength = 3
		return resp, nil
	})
	for _, tc := range []struct{ workspace, key, body string }{
		{"lab", "other/clip.mp4", stat},
		{"other", key, stat},
		{"lab", key, "invalid"},
		{"lab", key, "{}"},
	} {
		response = tc.body
		if _, err := client.PinObject(t.Context(), tc.workspace, root, tc.key); err == nil {
			t.Error("无效修订被固定")
		}
	}
	response = stat
	object, err := client.PinObject(t.Context(), "lab", root, key)
	if err != nil || object.Key != key || object.Size != 4 || object.Hash != "v1" {
		t.Fatalf("修订不正确: %v", err)
	}
	for _, status = range []int{200, 404, 412, 503} {
		if client.CheckMedia(t.Context(), "lab", root, object) == nil {
			t.Errorf("接受了长度不符或不可用的媒体 %d", status)
		}
	}
	status = 200
	if _, err := client.ReadSmall(t.Context(), "lab", root, object, 10); err == nil {
		t.Error("没有拒绝截断下载")
	}
	for _, downloadErr = range []error{context.Canceled, context.DeadlineExceeded, &net.DNSError{}, io.EOF} {
		err := client.CheckMedia(t.Context(), "lab", root, object)
		if err == nil || strings.Contains(err.Error(), "example.com") {
			t.Error("缺少安全下载错误")
		}
		if downloadErr == context.Canceled && !errors.Is(err, context.Canceled) {
			t.Error("取消原因丢失")
		}
	}
	for _, domain := range []string{"", "bad/path"} {
		grant.S3Endpoint = domain
		invalid := NewClient(fixtureGrant{grant})
		if _, _, _, err := invalid.download(t.Context(), "lab", root, object, http.MethodHead); err == nil {
			t.Error("没有有效下载地址时应失败")
		}
	}
}

// TestConditionalDelivery 验证条件写入成功、并发抢先写入、读后丢失与服务端拒绝。
func TestConditionalDelivery(t *testing.T) {
	root := storage.Location{ConnectionID: "dest", Bucket: "results", Prefix: "out/"}
	grant := &resultGrant{target: Connection{
		WorkspaceID: "lab",
		Location:    root,
		Purpose:     storage.Result,
		AccessKey:   "example",
		SecretKey:   "test",
		S3Endpoint:  "https://s3.cn-south-1.qiniucs.com",
	}}
	for _, tc := range []struct {
		statuses   []int
		ok, reused bool
	}{
		{[]int{404, 200, 200}, true, false},
		{[]int{404, 412, 200}, true, true},
		{[]int{404, 200, 404}, false, false},
		{[]int{404, 403}, false, false},
		{[]int{404, 200, 503}, false, false},
		{[]int{0}, false, false},
	} {
		writer := NewResultWriter(grant)
		next := 0
		writer.client.Transport = s3TestTransport(func(req *http.Request) (*http.Response, error) {
			if next >= len(tc.statuses) {
				t.Fatal("额外的存储请求")
			}
			if (req.Method == http.MethodPut) != (next == 1) {
				t.Fatal("写入与回读顺序不符")
			}
			status := tc.statuses[next]
			next++
			if status == 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return s3TestResponse(status, "sample"), nil
		})
		reused, err := writer.WriteResult(t.Context(), "lab", root, "episode/result", []byte("sample"))
		if next != len(tc.statuses) || (err == nil) != tc.ok || reused != tc.reused {
			t.Errorf("回读结果错误 %v: %v", tc.statuses, err)
		}
	}
}
