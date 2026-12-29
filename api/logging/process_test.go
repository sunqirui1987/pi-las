// 本文件核对依赖错误分类，确保错误原文不作为诊断原因。
package logging

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// TestFailureReasons 文件、子进程与网络错误均应返回可检索的固定原因。
func TestFailureReasons(t *testing.T) {
	for err, want := range map[error]string{
		nil:                      "unexpected_exit",
		context.Canceled:         "canceled",
		context.DeadlineExceeded: "timeout",
		exec.ErrNotFound:         "executable_not_found",
		os.ErrPermission:         "permission_denied",
		io.EOF:                   "process_start_failed",
	} {
		if ProcessFailure("test", "start", err).Reason != want {
			t.Error(want)
		}
	}
	err := exec.CommandContext(t.Context(), "sh", "-c", "exit 7").Run()
	failure := ProcessFailure("test", "run", err)
	if failure.ExitCode == nil || *failure.ExitCode != 7 || failure.Reason != "nonzero_exit" {
		t.Fatal("缺少退出码")
	}
	for err, want := range map[error]string{
		os.ErrNotExist:   "file_missing",
		os.ErrPermission: "permission_denied",
		syscall.ENOSPC:   "storage_exhausted",
		io.EOF:           "file_io_failed",
	} {
		if FileReason(err) != want {
			t.Error(want)
		}
	}
	for err, want := range map[error]string{
		context.Canceled:                    "canceled",
		context.DeadlineExceeded:            "timeout",
		&tls.CertificateVerificationError{}: "tls_certificate",
		tls.RecordHeaderError{}:             "tls_protocol",
		&net.DNSError{}:                     "dns",
		syscall.ECONNREFUSED:                "connection_refused",
		syscall.EPIPE:                       "connection_reset",
		io.EOF:                              "unexpected_eof",
		os.ErrPermission:                    "connection_error",
	} {
		if NetworkReason(err) != want {
			t.Error(want)
		}
	}
}
