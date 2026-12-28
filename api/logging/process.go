// 本文件为本地进程与暂存文件失败提供安全诊断，不读取命令参数或标准错误。
package logging

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// ProcessFailure 只记录执行阶段、启动类别或退出码；不记录本地文件路径。
func ProcessFailure(component, operation string, err error) Failure {
	failure := Failure{Component: component, Operation: operation, Reason: "process_start_failed"}
	var exited *exec.ExitError
	switch {
	case err == nil:
		failure.Reason = "unexpected_exit"
	case errors.Is(err, context.Canceled):
		failure.Reason = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		failure.Reason = "timeout"
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		failure.Reason = "executable_not_found"
	case errors.Is(err, os.ErrPermission):
		failure.Reason = "permission_denied"
	case errors.As(err, &exited):
		failure.Reason = "nonzero_exit"
		code := exited.ExitCode()
		failure.ExitCode = &code
		if code < 0 {
			failure.Reason = "terminated"
		}
	}
	return failure
}

// FileReason 区分可操作的 I/O 故障，不返回对象名、路径或底层正文。
func FileReason(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "file_missing"
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return "storage_exhausted"
	default:
		return "file_io_failed"
	}
}
