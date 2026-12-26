// 本文件移除旧直连交付的写入约束，不改写历史任务。
package migration

import (
	"strings"

	"gorm.io/gorm"
)

// retireReleaseModel 删除废弃的派发标记，为已有任务保留原计划及结果。
func (table *tableShape) retireReleaseModel(db *gorm.DB, model any, apply bool) error {
	migrator := db.Migrator()
	for _, column := range []string{"approved", "dispatched", "endpoint"} {
		if _, exists := table.columns[column]; !exists {
			continue
		}
		if !apply {
			return missing("pilas_releases." + column)
		}
		if err := migrator.DropColumn(model, column); err != nil {
			return migrationError("移除旧模型派发字段 "+column, err)
		}
	}
	definition := table.constraints["release_status"]
	if definition == "" || (strings.Contains(definition, "'REVIEW'") && !strings.Contains(definition, "'CONSENT'")) {
		return nil
	}
	if !apply {
		return missing("release_status")
	}
	if err := migrator.DropConstraint(model, "release_status"); err != nil {
		return migrationError("移除旧交付状态约束", err)
	}
	// PostgreSQL 的 NOT VALID 仍约束新写入，但不改写历史的待外发状态。
	const check = "ALTER TABLE pilas_releases ADD CONSTRAINT release_status CHECK (status IN ('QUEUED','RUNNING','REVIEW','REJECTED','FAILED','READY','FROZEN')) NOT VALID"
	return migrationError("限制交付状态", db.Exec(check).Error)
}
