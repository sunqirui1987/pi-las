// Package migration 初始化并核验当前 PostgreSQL 工作台结构。
package migration

import (
	"context"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

// migrationLockID 在同一数据库内串行化结构部署，事务结束时由 PostgreSQL 释放。
const migrationLockID int64 = 189721441

// Apply 在同一事务初始化结构并登记发布 ID，失败时回滚结构与登记。
func Apply(ctx context.Context, db *gorm.DB) error {
	ids, err := builtin.IDs()
	if err != nil {
		return err
	}
	created := make([]string, 0, len(ids))
	err = withSchemaLock(ctx, db, "开启或提交结构迁移事务", func(tx *gorm.DB) error {
		if err := applySchema(ctx, tx); err != nil {
			return err
		}
		catalog := store.NewOperatorRegistry(store.NewDatabase(tx))
		for _, id := range ids {
			inserted, err := catalog.Register(ctx, domain.WorkspaceID, id)
			if err != nil {
				return fmt.Errorf("登记 %s: %w", id, err)
			}
			if inserted {
				created = append(created, id)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	logger := logging.FromContext(ctx)
	for _, id := range created {
		logger.InfoContext(ctx, "migration.operator_registered", "workspace_id", domain.WorkspaceID, "operator_id", id)
	}
	return nil
}

// withSchemaLock 在事务中串行化结构初始化，保留回调提供的安全错误。
func withSchemaLock(ctx context.Context, db *gorm.DB, operation string, apply func(*gorm.DB) error) error {
	var callbackErr error
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// GORM 不提供 PostgreSQL 事务级锁；检查和 DDL 必须共用同一个事务。
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", migrationLockID).Error; err != nil {
			callbackErr = migrationError("领取数据库迁移锁", err)
			return callbackErr
		}
		callbackErr = apply(tx)
		return callbackErr
	})
	return logging.DatabaseTransactionError(operation, err, callbackErr)
}

// applySchema 初始化尚无工作台表的 schema，已有表必须完全符合当前结构。
func applySchema(ctx context.Context, tx *gorm.DB) error {
	// 限定未限定名的 GORM DDL 和写入，避免 search_path 回退到其他 schema。
	if err := tx.Exec("SELECT set_config('search_path', quote_ident(current_schema()), true)").Error; err != nil {
		return migrationError("限定迁移 schema", err)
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
}

// migrationError 仅保留操作与 PostgreSQL 错误分类，不输出驱动原始详情。
func migrationError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return logging.DatabaseError(operation, err)
}
