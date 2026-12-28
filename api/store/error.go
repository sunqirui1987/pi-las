package store

// 本文件把仓储失败转换为安全的数据库诊断。

import (
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// databaseError 给出操作与失败类型，避免将数据库中的私有数据带入日志。
func databaseError(operation string, err error) error {
	return logging.DatabaseError(operation, err)
}

// notFound 统一隐藏其他工作空间或调用者拥有的资源。
func notFound(field string) error {
	return domain.Problem("NOT_FOUND", field, "未找到指定资源")
}
