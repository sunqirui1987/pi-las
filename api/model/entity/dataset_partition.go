// 本文件保存分区执行检查点，零号分区只负责按页发现录制。
package entity

import "time"

// DatasetPartition 将输入修订、共享登记、运行编号和导出结果固定在同一条可接管记录。
type DatasetPartition struct {
	WorkspaceID string       `gorm:"column:workspace_id;type:text;primaryKey;uniqueIndex:pilas_partition_path,priority:1;index:pilas_failed_partitions,priority:1,where:failure <> '';index:pilas_partition_queue,priority:1,where:next_at IS NOT NULL"`
	BatchID     string       `gorm:"column:batch_id;type:text;primaryKey;index:pilas_failed_partitions,priority:2;index:pilas_partition_queue,priority:3;uniqueIndex:pilas_partition_path,priority:2"`
	Position    int64        `gorm:"column:position;type:bigint;primaryKey;autoIncrement:false;index:pilas_failed_partitions,priority:3;index:pilas_partition_queue,priority:4"`
	Batch       DatasetBatch `gorm:"foreignKey:WorkspaceID,BatchID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
	Prefix      string       `gorm:"column:prefix;type:text;not null;uniqueIndex:pilas_partition_path,priority:3"`
	Marker      string       `gorm:"column:marker;type:text;not null"`
	Phase       string       `gorm:"column:phase;type:text;not null;check:pilas_partition_phase,phase IN ('SCAN','IMPORT','CONVERT','SUBMIT','POLL','EXPORT','DONE')"`
	Failure     string       `gorm:"column:failure;type:text;not null"`
	Lease       string       `gorm:"column:lease;type:text;not null"`
	NextAt      *time.Time   `gorm:"column:next_at;type:timestamptz;index:pilas_partition_queue,priority:2"`
	DatasetID   string       `gorm:"column:dataset_id;type:text;not null"`
	Revision    string       `gorm:"column:revision;type:text;not null"`
	RunID       string       `gorm:"column:run_id;type:text;not null"`
	ResultID    string       `gorm:"column:result_id;type:text;not null"`
	Bytes       int64        `gorm:"column:bytes;type:bigint;not null"`
	Episodes    int64        `gorm:"column:episodes;type:bigint;not null"`
}

// TableName 返回分区检查点表。
func (DatasetPartition) TableName() string {
	return "pilas_dataset_partitions"
}
