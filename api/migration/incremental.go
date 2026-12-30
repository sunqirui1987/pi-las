// 本文件按发布顺序声明已有工作台允许的结构变更，不推断未知表的用途。
package migration

import (
	"maps"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

const (
	verificationTable   = "pilas_operator_verifications"
	verificationArchive = "archive_pilas_operator_verifications"
)

// applyIncremental 在迁移事务锁内按来源结构执行升级，返回本次实际执行的步骤。
func applyIncremental(tx *gorm.DB, tables map[string]*tableShape) ([]string, error) {
	// 上一版移除了算子验证要求，同时引入 LAS 连接。旧表是这次升级的依据，
	// 当前工作台意外丢失连接表时不能用空表掩盖数据丢失。
	verification := tables[verificationTable]
	if verification == nil {
		return nil, nil
	}
	if !matchesVerificationTable(verification) {
		return nil, incompatible("待归档表 pilas_operator_verifications 与已知结构不符")
	}
	var steps []string
	las := &entity.LASConnection{}
	if tables[las.TableName()] == nil {
		if err := tx.Migrator().CreateTable(las); err != nil {
			return nil, migrationError("新增 LAS 连接表", err)
		}
		steps = append(steps, "create_las_connections")
	}
	// 原地改名保留记录、索引和权限。目标名被占用时由 PostgreSQL 拒绝并回滚整次迁移。
	if err := tx.Migrator().RenameTable(verificationTable, verificationArchive); err != nil {
		return nil, migrationError("归档算子验证表到 "+verificationArchive, err)
	}
	return append(steps, "archive_operator_verifications"), nil
}

// matchesVerificationTable 只识别已发布的旧表形状，避免归档同名的自定义表。
func matchesVerificationTable(table *tableShape) bool {
	requiredText := columnShape{dataType: "text", notNull: true}
	columns := map[string]columnShape{
		"workspace_id":        requiredText,
		"operator_id":         requiredText,
		"connection_revision": requiredText,
		"config_revision":     requiredText,
	}
	return table.primaryKey == "workspace_id,operator_id" &&
		maps.Equal(table.columns, columns) &&
		len(table.constraints) == 0 &&
		len(table.indexes) == 0
}
