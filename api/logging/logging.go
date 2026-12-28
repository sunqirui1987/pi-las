// Package logging 统一后端结构化事件和上下文关联，不持久化业务数据。
package logging

import (
	"context"
	"io"
	"log/slog"
	"time"
)

// New 用 JSON 输出可采集的运行日志，时间一律为 UTC。
func New(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{ReplaceAttr: utcTime}))
}

// utcTime 统一不同部署时区的日志时间，便于比对上游与后台事件。
func utcTime(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 0 && attr.Key == slog.TimeKey {
		return slog.Time(attr.Key, attr.Value.Time().UTC())
	}
	return attr
}

// loggerKey 隔离诊断上下文，不改变认证身份和业务范围。
type loggerKey struct{}

// WithLogger 绑定已配置的日志输出，便于在真实链路中测试日志。
func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

// FromContext 读取已绑定的日志字段，独立进程和直接调用使用默认输出。
func FromContext(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.Default()
}

// DurationMS 保留亚毫秒精度，并与日志字段的毫秒单位一致。
func DurationMS(since time.Time) float64 {
	return float64(time.Since(since).Microseconds()) / 1000
}
