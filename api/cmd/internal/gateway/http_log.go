// 本文件接收 net/http 的连接诊断，只记录固定分类，不转发原始文本。
package gateway

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"strings"
	"syscall"
)

// httpErrorLog 处理不属于具体路由请求的标准库错误。
func httpErrorLog(logger *slog.Logger) *log.Logger {
	return log.New(&httpLogWriter{logger: logger}, "", 0)
}

// httpLogWriter 只识别标准库固定前缀，避免记入对端地址、请求数据或 panic 值。
type httpLogWriter struct {
	logger *slog.Logger
}

// Write 将连接级诊断映射为固定事件，原内容不会进入输出。
func (w *httpLogWriter) Write(line []byte) (int, error) {
	message := string(line)
	level := slog.LevelWarn
	reason := "server_transport_error"
	switch {
	case strings.HasPrefix(message, "http: TLS handshake error"):
		reason = "tls_handshake_failed"
	case strings.HasPrefix(message, "http: Accept error"):
		reason = "accept_failed"
	case strings.HasPrefix(message, "http: panic serving"):
		level = slog.LevelError
		reason = "connection_panic"
	case strings.HasPrefix(message, "http: superfluous response.WriteHeader"):
		reason = "duplicate_response_status"
	}
	w.logger.Log(context.Background(), level, "http.server_diagnostic", "component", "http", "reason", reason)
	return len(line), nil
}

// listenFailureReason 区分绑定和关闭的常见失败，不记录本地地址或进程参数。
func listenFailureReason(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, syscall.EADDRINUSE):
		return "address_in_use"
	case errors.Is(err, syscall.EADDRNOTAVAIL):
		return "address_unavailable"
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	default:
		return "listener_error"
	}
}
