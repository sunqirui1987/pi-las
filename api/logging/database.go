// 本文件只提取 PostgreSQL 分类码及受控的操作名，不读取驱动消息或 SQL。
package logging

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// sqlState 提供 PostgreSQL 的标准故障分类。
type sqlState interface {
	// SQLState 返回五位分类码，不返回驱动诊断正文。
	SQLState() string
}

// DatabaseError 将仓储和迁移故障转换为安全的操作、分类码或连接原因。
func DatabaseError(operation string, cause error) error {
	if cause == nil {
		return nil
	}
	failure := Failure{Component: "postgres", Operation: operation, Reason: "database_error"}
	safe := fmt.Errorf("%s: 数据库操作失败", operation)
	var network net.Error
	code := SQLState(cause)
	switch {
	case errors.Is(cause, context.Canceled):
		failure.Reason = "canceled"
		safe = fmt.Errorf("%s: %w", operation, context.Canceled)
	case errors.Is(cause, context.DeadlineExceeded):
		failure.Reason = "timeout"
		safe = fmt.Errorf("%s: %w", operation, context.DeadlineExceeded)
	case code != "":
		failure.Reason = "sqlstate"
		failure.SQLState = code
		safe = fmt.Errorf("%s: PostgreSQL SQLSTATE %s", operation, code)
	case errors.As(cause, &network):
		failure.Reason = NetworkReason(cause)
	}
	return Diagnose(safe, failure)
}

// SQLState 只读取驱动的标准分类码，也用于仓储识别唯一约束冲突。
func SQLState(err error) string {
	var state sqlState
	if errors.As(err, &state) {
		if code := state.SQLState(); validSQLState(code) {
			return code
		}
	}
	return ""
}

// DatabaseTransactionError 保留回调已分类的业务或仓储错误，只转换尚未分类的事务故障。
func DatabaseTransactionError(operation string, cause, callbackErr error) error {
	if cause == nil || callbackErr != nil {
		return cause
	}
	return DatabaseError(operation, cause)
}

// validSQLState 拒绝不符合标准格式的驱动扩展文本。
func validSQLState(code string) bool {
	if len(code) != 5 {
		return false
	}
	for _, char := range code {
		if !(char >= '0' && char <= '9') && !(char >= 'A' && char <= 'Z') {
			return false
		}
	}
	return true
}
