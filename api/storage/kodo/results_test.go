// 本文件模拟七牛写入已完成但响应丢失的场景，检查重入、冲突和权限。
package kodo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// resultGrant 为测试固定一个结果根，故意不信任调用者传入的范围。
type resultGrant struct {
	target Connection
}

// ResultLocations 返回测试根。
func (g *resultGrant) ResultLocations(context.Context, string) ([]storage.Location, error) {
	return []storage.Location{g.target.Location}, nil
}

// ResultConnection 模拟返回固定授权，写入端仍须独立复核范围。
func (g *resultGrant) ResultConnection(context.Context, string, storage.Location) (Connection, error) {
	return g.target, nil
}

// TestResultRecovery 断线后只核对原对象，冲突、越权及路径越界都不产生额外写入。
func TestResultRecovery(t *testing.T) {
	root := storage.Location{ConnectionID: "test", Bucket: "samples", Prefix: "out/"}
	grant := &resultGrant{target: Connection{
		WorkspaceID: "workspace",
		Purpose:     storage.Result,
		Location:    root,
		S3Endpoint:  "https://s3.cn-south-1.qiniucs.com",
		AccessKey:   "fixture-ak",
		SecretKey:   "fixture-sk",
	}}
	writer := NewResultWriter(grant)
	var requests, writes int
	writer.client.Transport = s3TestTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Path != "/samples/out/result/part" || !strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Fatal("写入地址或签名无效")
		}
		if req.Method == http.MethodPut {
			writes++
			data, err := io.ReadAll(req.Body)
			if err != nil || string(data) != "test" || req.Header.Get("If-None-Match") != "*" {
				t.Fatal("缺少条件写入或内容已变化")
			}
			return nil, io.ErrUnexpectedEOF
		}
		if writes == 0 {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("test"))}, nil
	})
	const key = "result/part"
	ctx := t.Context()
	if _, err := writer.WriteResult(ctx, "workspace", root, key, []byte("test")); err == nil {
		t.Fatal("响应丢失不应报告成功")
	}
	reused, err := writer.WriteResult(ctx, "workspace", root, key, []byte("test"))
	if err != nil || !reused {
		t.Fatal("未核验原对象")
	}
	_, err = writer.WriteResult(ctx, "workspace", root, key, []byte("else"))
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "CONFLICT" {
		t.Fatal("同长度异内容应拒绝")
	}
	if _, err := writer.WriteResult(ctx, "other", root, key, nil); err == nil {
		t.Fatal("工作台越权")
	}
	if _, err := writer.WriteResult(ctx, "workspace", root, "../input", nil); err == nil {
		t.Fatal("路径越界")
	}
	grant.target.AllowedPrefix = storage.CapturePrefix("rec_test")
	if _, err := writer.ReadResult(ctx, "workspace", root, key, 4); err == nil {
		t.Fatal("设备不能回读其他录制")
	}
	if _, err := writer.WriteResult(ctx, "workspace", root, key, []byte("test")); err == nil {
		t.Fatal("设备不能写入其他录制")
	}
	grant.target.AllowedPrefix = ""
	grant.target.Purpose = ""
	if _, err := writer.WriteResult(ctx, "workspace", root, key, nil); err == nil || writes != 1 || requests != 4 {
		t.Fatal("错误用途或重入触发了额外网络请求")
	}
}
