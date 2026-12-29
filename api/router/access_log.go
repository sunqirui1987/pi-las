// 本文件记录每个 HTTP 请求的结算结果，不读取请求或响应正文。
package router

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// responseLog 捕获实际 HTTP 状态和字节数，供结算日志使用。
type responseLog struct {
	http.ResponseWriter // 原始连接的响应能力；状态统计不缓存正文。
	status              int
	bytes               int64
	failure             error
	writeFailure        string
	identity            auth.Identity
	runID               string
	panicked            bool
	aborted             bool
}

// Unwrap 保留 net/http ResponseController 对底层响应能力的访问。
func (w *responseLog) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// WriteHeader 仅记录第一个最终状态，不把 HTTP 103 等提示当成结算状态。
func (w *responseLog) WriteHeader(status int) {
	w.ResponseWriter.WriteHeader(status)
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
}

// Write 记录实际送出的字节及安全的写入错误分类。
func (w *responseLog) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(body)
	w.bytes += int64(n)
	if err != nil {
		w.writeFailure = logging.NetworkReason(err)
	}
	return n, err
}

// RecordError 保留响应生成时的错误，仅在该请求结束时提取安全字段。
func (w *responseLog) RecordError(err error) {
	w.failure = err
}

// RecordActor 只接收已认证的工作台身份。
func (w *responseLog) RecordActor(identity auth.Identity) {
	w.identity = identity
}

// RecordRun 关联已提交的受理回执和后续 worker 事件。
func (w *responseLog) RecordRun(id string) {
	w.runID = id
}

// observeHTTP 生成服务端请求编号并记录集中结算；异常时不把 panic 值写入日志或响应。
func observeHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestID := domain.ID("req_")
		w.Header().Set(handler.RequestIDHeader, requestID)
		response := &responseLog{ResponseWriter: w}
		logger := logging.FromContext(r.Context()).With("request_id", requestID)
		r = r.WithContext(logging.WithLogger(r.Context(), logger))
		defer func() {
			if recovered := recover(); recovered != nil {
				committed := response.status != 0
				if recovered == http.ErrAbortHandler {
					response.aborted = true
				} else {
					response.panicked = true
					problem := domain.Problem("INTERNAL_ERROR", "", "服务未能完成请求")
					err := logging.Diagnose(problem, logging.Failure{Component: "http", Operation: "serve_request", Reason: "panic", Detail: logging.PanicSite()})
					if !committed {
						// 清掉可能在中途准备好的业务响应头，避免发送错误 Cookie 或长度。
						clear(w.Header())
						w.Header().Set(handler.RequestIDHeader, requestID)
						handler.Error(response, err)
					} else {
						response.RecordError(err)
					}
				}
				response.log(r, logger, start)
				if response.aborted || committed {
					panic(http.ErrAbortHandler)
				}
				return
			}
			response.log(r, logger, start)
		}()
		next.ServeHTTP(response, r)
	})
}

// log 记录服务端路由模板和明确选择的字段，不记录路径参数、查询或客户端传入的编号。
func (w *responseLog) log(r *http.Request, logger *slog.Logger, start time.Time) {
	status := w.status
	canceled := errors.Is(r.Context().Err(), context.Canceled) || errors.Is(w.failure, context.Canceled)
	if status == 0 && !canceled && !w.aborted {
		status = http.StatusOK
	}
	route := r.Pattern
	if route == "" || strings.HasPrefix(route, "/") {
		route = "unmatched"
	}
	attrs := []slog.Attr{
		slog.String("component", "http"), slog.String("method", methodForLog(r.Method)), slog.String("route", route),
		slog.Int("status", status), slog.Float64("duration_ms", logging.DurationMS(start)), slog.Int64("response_bytes", w.bytes),
	}
	if w.identity.Subject != "" {
		attrs = append(attrs, slog.String("auth_kind", string(w.identity.Kind)), slog.String("actor_id", w.identity.Subject), slog.String("workspace_id", w.identity.WorkspaceID))
	}
	if w.runID != "" {
		attrs = append(attrs, slog.String("run_id", w.runID))
	}
	if w.failure != nil {
		attrs = append(attrs, logging.ErrorAttrs(w.failure)...)
	} else if status >= 400 {
		// ServeMux 和 ServeContent 的拒绝没有领域错误，只记录标准状态含义。
		attrs = append(attrs, slog.String("detail", http.StatusText(status)))
	}
	if w.writeFailure != "" {
		attrs = append(attrs, slog.String("write_failure", w.writeFailure))
	}
	level := slog.LevelInfo
	outcome := "success"
	switch {
	case w.panicked || status >= 500:
		level, outcome = slog.LevelError, "server_error"
	case w.aborted:
		level, outcome = slog.LevelWarn, "aborted"
	case canceled:
		level, outcome = slog.LevelWarn, "canceled"
	case w.writeFailure != "":
		level, outcome = slog.LevelWarn, "write_failed"
	case status >= 400:
		level, outcome = slog.LevelWarn, "rejected"
	case isReceiptRefresh(route) && status == http.StatusOK:
		level = slog.LevelDebug
	}
	attrs = append(attrs, slog.String("outcome", outcome))
	logger.LogAttrs(r.Context(), level, "http.request", attrs...)
}

// isReceiptRefresh 降低客户端轮询的日志量，不影响后台查上游或其他请求。
func isReceiptRefresh(route string) bool {
	switch route {
	case consoleOperatorPoll, adminOperatorPoll, clientOperatorPoll, consoleTaskList, consoleWorkflowList, consoleWorkflowRun:
		return true
	default:
		return false
	}
}

// methodForLog 只记录 HTTP 标准方法，拒绝把未知方法值写进日志。
func methodForLog(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return "OTHER"
	}
}
