// 本文件退役旧的个人归属约束，不复制或重新分配历史数据。
package migration

import (
	"gorm.io/gorm"
)

// projectKey 只识别已知的项目外键，未知约束保留原样。
func projectKey(table string) string {
	switch table {
	case "pilas_project_tokens":
		return "fk_pilas_project_tokens_project"
	case "pilas_kodo_connections":
		return "fk_pilas_kodo_connections_project"
	case "pilas_operator_versions":
		return "fk_pilas_operator_versions_project_record"
	}
	return ""
}

// retireProjectKeys 移除已知的旧归属约束，工作台范围不再引用用户表。
func (table *tableShape) retireProjectKeys(db *gorm.DB, model any, name string, apply bool) error {
	keys := []string{projectKey(name), "fk_" + name + "_owner"}
	for index, target := range []string{"pilas_projects", "pilas_users"} {
		key := keys[index]
		if keys[0] == "" || table.constraints[key] != target {
			continue
		}
		if !apply {
			return missing(key)
		}
		if err := db.Migrator().DropConstraint(model, key); err != nil {
			return migrationError("退役个人归属外键 "+key, err)
		}
	}
	const globalVersionIndex = "pilas_operator_version_key"
	if name == "pilas_operator_versions" && table.indexes[globalVersionIndex] {
		if !apply {
			return missing(globalVersionIndex + " 退役")
		}
		// 工作台范围和历史范围可以各自发布同一个标识与版本，仍由复合主键保证唯一。
		if err := db.Migrator().DropIndex(model, globalVersionIndex); err != nil {
			return migrationError("退役算子全库唯一索引", err)
		}
	}
	// 旧表额外的必填列不能阻挡现有模型插入；仅补空字符串默认值，不改历史引用。
	if name == "pilas_datasets" && table.columns["source_run_id"] == "text" && !table.sourceDefault {
		if !apply {
			return missing("pilas_datasets.source_run_id 默认值")
		}
		// GORM 无法为未注册列单独设置默认值。
		return migrationError("设置数据集来源默认值", db.Exec("ALTER TABLE pilas_datasets ALTER COLUMN source_run_id SET DEFAULT ''").Error)
	}
	return nil
}
