// Package migration 初始化、增量迁移并核验当前 PostgreSQL 工作台结构。
package migration

import (
	"context"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	nodebuiltin "github.com/sunqirui1987/pi-las/api/service/worknode/builtin"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

// migrationLockID 在同一数据库内串行化结构部署，事务结束时由 PostgreSQL 释放。
const migrationLockID int64 = 189721441

// Apply 在同一事务初始化或升级结构并登记发布 ID，失败时回滚结构与登记。
func Apply(ctx context.Context, db *gorm.DB) error {
	ids, err := nodebuiltin.CheckRelease(builtin.Tasks(nil, nil, nil))
	if err != nil {
		return err
	}
	created := make([]string, 0, len(ids))
	var applied []string
	err = withSchemaLock(ctx, db, "开启或提交结构迁移事务", func(tx *gorm.DB) error {
		steps, err := applySchema(ctx, tx)
		if err != nil {
			return err
		}
		applied = steps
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
	// 迁移和登记同一事务提交后才能报告成功，避免回滚时留下误导性的归档记录。
	logger := logging.FromContext(ctx)
	for _, step := range applied {
		logger.InfoContext(ctx, "migration.step_applied", "step", step)
	}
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

// applySchema 只在当前 schema 内建表或执行声明的增量步骤，返回待提交的步骤名。
func applySchema(ctx context.Context, tx *gorm.DB) ([]string, error) {
	// 限定 GORM DDL 和写入，避免 search_path 回退到其他 schema。
	if err := tx.Exec("SELECT set_config('search_path', quote_ident(current_schema()), true)").Error; err != nil {
		return nil, migrationError("限定迁移 schema", err)
	}
	tables, err := inspect(tx)
	if err != nil {
		return nil, err
	}
	if len(tables) != 0 {
		steps, err := applyIncremental(tx, tables)
		if err != nil {
			return nil, err
		}
		if len(steps) == 0 {
			return nil, checkSchema(tx, tables)
		}
		// DDL 后重新读取事务中的目录，不允许其他必需表的漂移随升级提交。
		return steps, Check(ctx, tx)
	}
	for _, model := range schemaModels() {
		if err := tx.Migrator().CreateTable(model); err != nil {
			return nil, migrationError("创建工作台表", err)
		}
	}
	return nil, Check(ctx, tx)
}

// migrationError 仅保留操作与 PostgreSQL 错误分类，不输出驱动原始详情。
func migrationError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return logging.DatabaseError(operation, err)
}
