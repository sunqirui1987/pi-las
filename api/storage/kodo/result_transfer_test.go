// 本文件通过模拟对象存储响应验证条件写入、回读校验和读取上限。
package kodo

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestResultTransfer 模拟创建、竞争和上游故障，写入确认必须以回读内容为准。
func TestResultTransfer(t *testing.T) {
	root := storage.Location{ConnectionID: "out", Bucket: "samples", Prefix: "results/"}
	writer := NewResultWriter(&resultGrant{target: Connection{
		WorkspaceID: "workspace",
		Purpose:     storage.Result,
		Location:    root,
		S3Endpoint:  "https://s3.cn-south-1.qiniucs.com",
		AccessKey:   "fixture-ak",
		SecretKey:   "fixture-sk",
	}})
	const key = "recording/part"
	for _, tc := range []struct {
		name   string
		put    int
		get    int
		body   string
		reused bool
		code   string
	}{
		{"新建", 201, 200, "data", false, ""},
		{"并发写入相同内容", 412, 200, "data", true, ""},
		{"并发写入不同内容", 412, 200, "else", false, "CONFLICT"},
		{"拒绝写入", 403, 0, "", false, "STORAGE_UNAVAILABLE"},
		{"写后丢失", 200, 404, "", false, "STORAGE_UNAVAILABLE"},
		{"拒绝核验", 200, 403, "", false, "STORAGE_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var methods []string
			writer.client.Transport = s3TestTransport(func(req *http.Request) (*http.Response, error) {
				methods = append(methods, req.Method)
				switch len(methods) {
				case 1:
					return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
				case 2:
					return &http.Response{StatusCode: tc.put, Body: http.NoBody}, nil
				default:
					return &http.Response{StatusCode: tc.get, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
				}
			})
			reused, err := writer.WriteResult(t.Context(), "workspace", root, key, []byte("data"))
			want := "GET PUT GET"
			if tc.get == 0 {
				want = "GET PUT"
			}
			if strings.Join(methods, " ") != want || reused != tc.reused {
				t.Fatal("写入顺序或复用标记不符")
			}
			var problem *domain.Error
			if tc.code == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.As(err, &problem) || problem.Code != tc.code {
				t.Fatal("未按核验结果拒绝写入")
			}
		})
	}
	// 读取时多保留一个字节供上层识别长度不符，禁止无界缓冲。
	requests := 0
	writer.client.Transport = s3TestTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != "GET" || req.URL.Path != "/samples/results/"+key {
			t.Fatal("回读请求越界")
		}
		switch requests {
		case 1:
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data-extra"))}, nil
		case 2:
			return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
		default:
			return nil, io.ErrUnexpectedEOF
		}
	})
	for _, size := range []int64{0, 256<<20 + 1} {
		if _, err := writer.ReadResult(t.Context(), "workspace", root, key, size); err == nil || requests != 0 {
			t.Fatal("非法长度触发外部访问")
		}
	}
	body, err := writer.ReadResult(t.Context(), "workspace", root, key, 4)
	if err != nil || string(body) != "data-" {
		t.Fatal("读取未限定到声明长度加一")
	}
	for range 2 {
		body, err := writer.ReadResult(t.Context(), "workspace", root, key, 4)
		var problem *domain.Error
		if body != nil || !errors.As(err, &problem) || problem.Code != "STORAGE_UNAVAILABLE" {
			t.Fatal("未正确分类上游读取失败")
		}
	}
}
