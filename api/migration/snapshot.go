// 本文件在允许换绑前固定当前共享快照的原始存储位置。
package migration

import (
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
)

// pinSnapshotLocations 保留对象清单和历史范围；GORM 不支持带复合键连接的 UPDATE FROM。
func pinSnapshotLocations(db *gorm.DB, apply bool) error {
	const missingLocation = "s.connection_id = '' AND d.source = 'KODO' AND d.connection_id <> ''"
	if apply {
		// 复合键链接限制到当前共享目录，已有位置不随登记更新。
		err := db.Exec("UPDATE pilas_snapshots AS s SET connection_id = d.connection_id, bucket = d.bucket, prefix = d.prefix "+
			"FROM pilas_datasets AS d WHERE s.project = ? AND s.project = d.project AND s.dataset_id = d.id AND "+missingLocation,
			domain.WorkspaceID).Error
		return migrationError("固定已有快照的读取位置", err)
	}
	var count int64
	err := db.Model(&entity.Snapshot{}).Table("pilas_snapshots AS s").
		Joins("JOIN pilas_datasets AS d ON s.project = d.project AND s.dataset_id = d.id").
		Where("s.project = ? AND "+missingLocation, domain.WorkspaceID).Count(&count).Error
	if err != nil {
		return migrationError("检查已有快照的读取位置", err)
	}
	if count != 0 {
		return missing("pilas_snapshots.location")
	}
	return nil
}
