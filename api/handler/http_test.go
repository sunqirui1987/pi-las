// 本文件检查传输层的错误映射、请求编号和失败响应的缓存策略。
package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// TestFailureResponse 校验客户端可以按错误类别退避，并能用响应编号关联日志。
func TestFailureResponse(t *testing.T) {
	for code, status := range map[string]int{
		"LOGIN_BUSY":             http.StatusTooManyRequests,
		"VIDEO_BUSY":             http.StatusTooManyRequests,
		"VIDEO_UNAVAILABLE":      http.StatusServiceUnavailable,
		"VIDEO_TOO_LONG":         http.StatusUnprocessableEntity,
		"STORAGE_UNAVAILABLE":    http.StatusBadGateway,
		"INPUT_REVISION_CHANGED": http.StatusConflict,
	} {
		response := httptest.NewRecorder()
		problem := domain.Problem(code, "video", "测试错误")
		Error(response, problem)
		var out domain.Error
		if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if response.Code != status || out.Code != code || out.Field != problem.Field {
			t.Errorf("%s 映射错误", code)
		}
		if out.RequestID == "" || out.RequestID != response.Header().Get(RequestIDHeader) || problem.RequestID != "" {
			t.Error("编号没有正确绑定到本次响应")
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Error("错误响应不能缓存")
		}
	}
}

// TestResponseFailure 验证序列化失败时不会先写成功状态，客户端取消后不再写入。
func TestResponseFailure(t *testing.T) {
	response := httptest.NewRecorder()
	Respond(response, http.StatusCreated, make(chan int))
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "chan") {
		t.Fatal("序列化失败未安全映射")
	}
	canceled := httptest.NewRecorder()
	Error(canceled, context.Canceled)
	if canceled.Body.Len() != 0 || len(canceled.Header()) != 0 {
		t.Fatal("请求取消后仍写入响应")
	}
}
