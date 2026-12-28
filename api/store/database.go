// Package store 实现 PostgreSQL 仓储；不在事务里等待外部服务。
package store

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/logging"
	"gorm.io/gorm"
)

// Database 为各领域仓储提供统一事务边界，不管理连接生命周期。
type Database struct {
	db *gorm.DB
}

// transactionKey 防止不同数据库的仓储误用同一个事务。
type transactionKey struct {
	database *Database
}

// NewDatabase 使用入口已经检查的 GORM 连接。
func NewDatabase(db *gorm.DB) *Database {
	return &Database{db: db}
}

// Session 返回绑定当前请求或事务的 GORM 会话。
func (d *Database) Session(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(transactionKey{database: d}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return d.db.WithContext(ctx)
}

// InTransaction 表明共享行锁能持有到当前业务操作提交。
func (d *Database) InTransaction(ctx context.Context) bool {
	return ctx.Value(transactionKey{database: d}) != nil
}

// Transaction 在回调成功后提交；嵌套调用共享外层事务，错误必须向外返回以触发回滚。
func (d *Database) Transaction(ctx context.Context, work func(context.Context) error) error {
	key := transactionKey{database: d}
	if ctx.Value(key) != nil {
		return work(ctx)
	}
	var callbackErr error
	err := d.Session(ctx).Transaction(func(tx *gorm.DB) error {
		callbackErr = work(context.WithValue(ctx, key, tx))
		return callbackErr
	})
	return logging.DatabaseTransactionError("开启或提交业务事务", err, callbackErr)
}
