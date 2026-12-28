// 本文件用实际路由与响应映射验证日志关联、取消及敏感字段隔离。
package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// TestRequestLogCorrelatesStorageFailure 核对响应和日志共用编号，且诊断不带入外部错误链。
func TestRequestLogCorrelatesStorageFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/datasets/{dataset_id}/preview", func(w http.ResponseWriter, r *http.Request) {
		handler.RecordActor(w, auth.Identity{Subject: "actor-log-test", WorkspaceID: "workspace-log-test", Kind: auth.ConsoleSession})
		problem := domain.Problem("STORAGE_UNAVAILABLE", r.PathValue("dataset_id"), "存储读取失败：列出对象（HTTP 403）")
		cause := errors.New("https://private-log-host/object?token=private-log-signature: private-log-upstream-body")
		handler.Error(w, logging.Diagnose(errors.Join(problem, cause), logging.Failure{
			Component: "kodo", Operation: "列出对象", Route: "list", Reason: "upstream_status", UpstreamStatus: 403,
			ConnectionID: "connection-log-test",
		}))
	})
	response, event := loggedRequest(t, observeHTTP(mux), http.MethodPost, "/internal/datasets/private-log-path/preview?key=private-log-query")
	var problem domain.Error
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusBadGateway || !strings.HasPrefix(problem.RequestID, "req_") ||
		problem.RequestID != response.Header().Get(handler.RequestIDHeader) || event["request_id"] != problem.RequestID {
		t.Fatal("响应、响应头与日志必须使用同一个服务端请求编号")
	}
	if event["msg"] != "http.request" || event["route"] != "POST /internal/datasets/{dataset_id}/preview" ||
		event["level"] != "ERROR" || event["status"] != float64(http.StatusBadGateway) || event["actor_id"] != "actor-log-test" ||
		event["workspace_id"] != "workspace-log-test" || event["code"] != "STORAGE_UNAVAILABLE" {
		t.Fatalf("请求日志缺少路由、状态、身份或业务错误码：%v", event)
	}
	failure, ok := event["failure"].(map[string]any)
	if !ok || failure["operation"] != "列出对象" || failure["route"] != "list" || failure["reason"] != "upstream_status" ||
		failure["upstream_status"] != float64(403) || failure["connection_id"] != "connection-log-test" {
		t.Fatalf("存储故障缺少操作、原因或关联信息：%v", event)
	}
}

// TestUnmatchedRequestLog 验证未匹配、方法错误和重定向不记入原始路径。
func TestUnmatchedRequestLog(t *testing.T) {
	for _, test := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/private-log-path", http.StatusNotFound},
		{http.MethodPost, "/healthz?key=private-log-query", http.StatusMethodNotAllowed},
		{http.MethodGet, "/private-log-path/../healthz?key=private-log-query", http.StatusMovedPermanently},
		{"private-log-method", "/healthz", http.StatusMethodNotAllowed},
	} {
		routes := New(nil, "http://127.0.0.1", Handlers{})
		response, event := loggedRequest(t, routes, test.method, test.path)
		if response.Code != test.status || event["status"] != float64(test.status) || event["request_id"] != response.Header().Get(handler.RequestIDHeader) {
			t.Fatalf("未记录 ServeMux 实际结算结果：%v", event)
		}
		if test.status >= 400 && event["route"] != "unmatched" {
			t.Fatalf("未匹配请求的路由标签不正确：%v", event)
		}
	}
}

// TestPanicRequestLog 验证未发送响应时返回安全 500；已发送响应后中断连接。
func TestPanicRequestLog(t *testing.T) {
	for _, committed := range []bool{false, true} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Set-Cookie", "private-log-cookie")
			if committed {
				w.WriteHeader(http.StatusAccepted)
			}
			panic("private-log-panic")
		})
		routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				recovered := recover()
				if (committed && recovered != http.ErrAbortHandler) || (!committed && recovered != nil) {
					t.Fatal("连接中断必须与响应是否已提交一致")
				}
			}()
			observeHTTP(mux).ServeHTTP(w, r)
		})
		response, event := loggedRequest(t, routes, http.MethodGet, "/")
		if !committed && (response.Code != http.StatusInternalServerError || response.Header().Get("Set-Cookie") != "") {
			t.Fatal("异常响应不应保留未提交的业务头")
		}
		failure, ok := event["failure"].(map[string]any)
		detail, _ := failure["detail"].(string)
		if !ok || event["level"] != "ERROR" || failure["reason"] != "panic" || !strings.Contains(detail, "TestPanicRequestLog") {
			t.Fatalf("异常应记录应用代码位置及原因：%v", event)
		}
	}
}

// TestCanceledRequestLog 验证取消不会被归类为成功或服务端故障。
func TestCanceledRequestLog(t *testing.T) {
	routes := observeHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		cancel()
		handler.Error(w, ctx.Err())
	}))
	response, event := loggedRequest(t, routes, http.MethodGet, "/")
	if response.Body.Len() != 0 || event["outcome"] != "canceled" || event["level"] != "WARN" || event["code"] != "CANCELED" {
		t.Fatalf("请求取消分类不正确：%v", event)
	}
}

// loggedRequest 用带敏感标记的请求触发日志，并要求每个请求只留一条结算记录。
func loggedRequest(t *testing.T, routes http.Handler, method, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var output bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&output))
	request := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader("private-log-body"))
	request.Header.Set(handler.RequestIDHeader, "private-log-request-id")
	request.Header.Set("Authorization", "Bearer private-log-token")
	request.Header.Set("Cookie", "session=private-log-cookie")
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	if strings.Contains(output.String(), "private-log-") {
		t.Fatal("日志泄漏了带敏感标记的输入")
	}
	var event map[string]any
	if err := json.Unmarshal(output.Bytes(), &event); err != nil {
		t.Fatalf("期望一条 JSON 请求日志：%v", err)
	}
	return response, event
}
