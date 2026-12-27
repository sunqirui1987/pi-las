// Package migration 初始化并核验当前 PostgreSQL 工作台结构。
package migration

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// migrationLockID 在同一数据库内串行化初始化，事务结束时由 PostgreSQL 释放。
const migrationLockID int64 = 189721441

// Apply 只从空工作台结构建表；已有结构时只读验证，建表失败则整体回滚。
func Apply(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// GORM 不提供 PostgreSQL 事务级锁；检查和 DDL 必须共用同一个事务。
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", migrationLockID).Error; err != nil {
			return migrationError("领取数据库迁移锁", err)
		}
		tables, err := inspect(tx)
		if err != nil {
			return err
		}
		if len(tables) != 0 {
			return checkSchema(tx, tables)
		}
		for _, model := range schemaModels() {
			if err := tx.Migrator().CreateTable(model); err != nil {
				return migrationError("创建工作台表", err)
			}
		}
		return Check(ctx, tx)
	})
}

// migrationError 仅保留操作与 PostgreSQL 错误分类，不输出驱动原始详情。
func migrationError(operation string, err error) error {
	if err == nil {
		return nil
	}
	// state 只匹配驱动错误的分类能力，避免读取详情。
	var state interface {
		// SQLState 返回可安全报告的 PostgreSQL 错误分类，不含原始错误详情。
		SQLState() string
	}
	if errors.As(err, &state) {
		return fmt.Errorf("%s: PostgreSQL SQLSTATE %s", operation, state.SQLState())
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%s: 数据库操作失败", operation)
}
