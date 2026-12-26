// 本文件删除平台默认模型，不修改已登记算子私有绑定。
package migration

import "gorm.io/gorm"

// retireDefaultModel 仅在显式迁移中移除不再使用的全局列。
func (table *tableShape) retireDefaultModel(db *gorm.DB, model any, apply bool) error {
	const column = "default_model_id"
	if _, exists := table.columns[column]; !exists {
		return nil
	}
	if !apply {
		return missing("pilas_assistant_settings." + column)
	}
	return migrationError("移除AI智能体平台默认模型", db.Migrator().DropColumn(model, column))
}
