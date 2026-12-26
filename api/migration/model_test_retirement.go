// 本文件移除模型测试的合成样本字段，并限制后续写入必须具有完整真实数据集绑定。
package migration

import (
	"strings"

	"gorm.io/gorm"
)

const modelTestSelectionCheck = "ALTER TABLE pilas_model_test_runs ADD CONSTRAINT pilas_model_test_selection_check CHECK (dataset_id <> '' AND sample_id <> '' AND input_revision <> '' AND camera_key <> '' AND snapshot_id <> '' AND target_connection_id <> '' AND target_bucket <> '' AND target_prefix <> '') NOT VALID"
const modelTestOutputCheck = "ALTER TABLE pilas_model_test_runs ADD CONSTRAINT pilas_model_test_output_check CHECK ((status = 'SUCCEEDED' AND result IS NOT NULL AND jsonb_typeof(result) = 'object') OR (status <> 'SUCCEEDED' AND result IS NULL)) NOT VALID"

// retireModelTestSyntheticInput 保留旧行，显式删除废弃列，并让新写入满足完整绑定。
func (table *tableShape) retireModelTestSyntheticInput(db *gorm.DB, model any, apply bool) error {
	_, hasSource := table.columns["source"]
	_, hasSample := table.columns["sample"]
	selection := table.constraints["pilas_model_test_selection_check"]
	output := table.constraints["pilas_model_test_output_check"]
	if !hasSource && !hasSample && completeModelTestSelection(selection) && strictModelTestOutput(output) {
		return nil
	}
	if !apply {
		return missing("pilas_model_test_runs.source/sample/selection")
	}
	migrator := db.Migrator()
	for _, name := range []string{"pilas_model_test_selection_check", "pilas_model_test_output_check", "pilas_model_test_source_check"} {
		if table.constraints[name] == "" {
			continue
		}
		if err := migrator.DropConstraint(model, name); err != nil {
			return migrationError("移除旧模型测试约束 "+name, err)
		}
	}
	for _, column := range []string{"source", "sample"} {
		if _, exists := table.columns[column]; !exists {
			continue
		}
		if err := migrator.DropColumn(model, column); err != nil {
			return migrationError("移除旧模型测试字段 "+column, err)
		}
	}
	// PostgreSQL 的 NOT VALID 保留不完整历史行，同时立即检查后续新增或更新的行。
	if err := db.Exec(modelTestSelectionCheck).Error; err != nil {
		return migrationError("限制模型测试完整绑定", err)
	}
	return migrationError("限制模型测试输出状态", db.Exec(modelTestOutputCheck).Error)
}

// strictModelTestOutput 确认输出约束不再允许空输入历史分支。
func strictModelTestOutput(definition string) bool {
	return definition != "" && !strings.Contains(definition, "snapshot_id = ''") &&
		strings.Contains(definition, "status = 'SUCCEEDED'") && strings.Contains(definition, "status <> 'SUCCEEDED'") &&
		strings.Contains(definition, "jsonb_typeof(result) = 'object'")
}

// completeModelTestSelection 判断同名约束已经覆盖全部真实输入及结果区字段。
func completeModelTestSelection(definition string) bool {
	if definition == "" || strings.Contains(definition, "source") || strings.Contains(definition, "sample <>") {
		return false
	}
	for _, field := range []string{"dataset_id", "sample_id", "input_revision", "camera_key", "snapshot_id", "target_connection_id", "target_bucket", "target_prefix"} {
		if !strings.Contains(definition, field+" <> ''") {
			return false
		}
	}
	return true
}
