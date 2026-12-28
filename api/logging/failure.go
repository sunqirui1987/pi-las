// 本文件提取允许记录的错误诊断，不读取外部错误正文。
package logging

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Failure 保存依赖或阶段的安全诊断。字符串须来自代码或已确认的服务端标识。
type Failure struct {
	Component      string
	Operation      string
	Reason         string
	Route          string
	Detail         string
	SQLState       string
	ConnectionID   string
	UpstreamStatus int
	Episode        *int64
	ExitCode       *int
}

// diagnosedError 为错误附加日志专用字段，保留原有的业务错误映射。
type diagnosedError struct {
	cause   error
	failure Failure
}

// Error 保留错误已有的文本行为；记录日志时须用 ErrorAttrs。
func (e *diagnosedError) Error() string {
	return e.cause.Error()
}

// Unwrap 允许业务层继续识别原错误或上下文取消。
func (e *diagnosedError) Unwrap() error {
	return e.cause
}

// Diagnose 附加安全诊断，不改变对外错误或重试决策。
func Diagnose(err error, failure Failure) error {
	return &diagnosedError{cause: err, failure: failure}
}

// DiagnoseIfMissing 补充尚未分类的故障，不覆盖存储或数据库已提供的诊断。
func DiagnoseIfMissing(err error, failure Failure) error {
	var diagnosed *diagnosedError
	if err == nil || errors.As(err, &diagnosed) {
		return err
	}
	return Diagnose(err, failure)
}

// ErrorAttrs 只记录领域错误的公开文案和显式提取的安全诊断，不输出 err.Error()。
func ErrorAttrs(err error) []slog.Attr {
	code := "INTERNAL_ERROR"
	attrs := make([]slog.Attr, 0, 3)
	var problem *domain.Error
	if errors.As(err, &problem) {
		code = problem.Code
		attrs = append(attrs, slog.String("detail", problem.Message))
	}
	reason := "unexpected_error"
	switch {
	case problem != nil:
		reason = "business_error"
	case errors.Is(err, context.Canceled):
		code = "CANCELED"
		reason = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "timeout"
	}
	attrs = append(attrs, slog.String("code", code))
	var diagnosed *diagnosedError
	if errors.As(err, &diagnosed) {
		return append(attrs, slog.Attr{Key: "failure", Value: slog.GroupValue(diagnosed.failure.attrs()...)})
	}
	return append(attrs, slog.Group("failure", "reason", reason))
}

// PanicSite 只提取应用函数和行号，不读取 panic 值、参数或本地路径。
func PanicSite() string {
	const module = "github.com/sunqirui1987/pi-las/"
	var pcs [24]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs[:])])
	for {
		frame, more := frames.Next()
		if function, ok := strings.CutPrefix(frame.Function, module); ok {
			return function + ":" + strconv.Itoa(frame.Line)
		}
		if !more {
			return ""
		}
	}
}

// attrs 跳过不可用字段，避免把错误、请求或配置对象交给日志编码器。
func (f Failure) attrs() []slog.Attr {
	attrs := []slog.Attr{slog.String("reason", f.Reason)}
	for _, attr := range []slog.Attr{
		slog.String("component", f.Component), slog.String("operation", f.Operation), slog.String("route", f.Route),
		slog.String("detail", f.Detail), slog.String("sqlstate", f.SQLState), slog.String("connection_id", f.ConnectionID),
	} {
		if attr.Value.String() != "" {
			attrs = append(attrs, attr)
		}
	}
	if f.UpstreamStatus > 0 {
		attrs = append(attrs, slog.Int("upstream_status", f.UpstreamStatus))
	}
	if f.Episode != nil {
		attrs = append(attrs, slog.Int64("episode_index", *f.Episode))
	}
	if f.ExitCode != nil {
		attrs = append(attrs, slog.Int("exit_code", *f.ExitCode))
	}
	return attrs
}

// NetworkReason 区分网络错误的可操作原因，不返回 URL、主机名或操作系统诊断正文。
func NetworkReason(err error) string {
	var certificate *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var tlsRecord tls.RecordHeaderError
	var dns *net.DNSError
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return "timeout"
	case errors.As(err, &certificate), errors.As(err, &authority), errors.As(err, &hostname), errors.As(err, &invalid):
		return "tls_certificate"
	case errors.As(err, &tlsRecord):
		return "tls_protocol"
	case errors.As(err, &dns):
		return "dns"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "connection_reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected_eof"
	default:
		return "connection_error"
	}
}
