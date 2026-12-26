package store

import (
	"context"
	"errors"
	"fmt"
)

// sqlState 提供可安全报告的 PostgreSQL 错误分类，不包含错误详情或输入值。
type sqlState interface {
	// SQLState 返回 PostgreSQL 分类码，不读取数据库驱动的原始错误正文。
	SQLState() string
}

// databaseError 给出操作与失败类型，避免将数据库中的私有数据带入日志。
func databaseError(operation string, err error) error {
	var state sqlState
	switch {
	case errors.As(err, &state):
		return fmt.Errorf("%s: PostgreSQL SQLSTATE %s", operation, state.SQLState())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", operation, err)
	default:
		return fmt.Errorf("%s: 数据库操作失败", operation)
	}
}
