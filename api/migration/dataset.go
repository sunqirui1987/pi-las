// 本文件更新来源约束，保留既有数据集记录。
package migration

import "gorm.io/gorm"

// retireDatasetSourceCheck 在同一迁移事务移除旧检查，由实体声明更完整的新约束。
func (table *tableShape) retireDatasetSourceCheck(db *gorm.DB, model any, apply bool) error {
	for _, previous := range []string{"pilas_dataset_source", "pilas_dataset_source_kind"} {
		if table.constraints[previous] == "" {
			continue
		}
		if !apply {
			return missing("pilas_dataset_binding_state")
		}
		if err := db.Migrator().DropConstraint(model, previous); err != nil {
			return migrationError("更新数据集来源约束", err)
		}
	}
	return nil
}
