// 本文件声明原生录制、云端目录与共享数据集之间的绑定约束。
package entity

import "time"

// DatasetNameIndex 是工作台内不区分大小写的登记名称唯一索引。
const DatasetNameIndex = "pilas_datasets_unique_name"

// DatasetFormat 是所有就绪数据集的唯一格式。
const DatasetFormat = "LEROBOT_V3"

// Dataset 登记共享工作台的数据目录或待绑定记录，不保存对象正文。
type Dataset struct {
	ArtifactID *string         `gorm:"column:artifact_id;type:text;index"`
	Artifact   *ConversionTask `gorm:"foreignKey:WorkspaceID,ArtifactID;references:WorkspaceID,Revision;constraint:OnDelete:RESTRICT"`

	CreatedAt    *time.Time `gorm:"column:created_at;type:timestamptz;autoCreateTime;index:pilas_dataset_created,priority:2,sort:desc nulls last"`
	Device       *string    `gorm:"column:device;type:text"`
	RecordedAt   *time.Time `gorm:"column:recorded_at;type:timestamptz"`
	DurationNS   *int64     `gorm:"column:duration_ns;type:bigint"`
	RecordingID  *string    `gorm:"column:recording_id;type:text;uniqueIndex:pilas_recording_link,priority:2"`
	Recording    *Capture   `gorm:"foreignKey:WorkspaceID,RecordingID;references:WorkspaceID,ID;constraint:OnDelete:RESTRICT"`
	Source       string     `gorm:"column:source;type:text;not null;check:pilas_recording_binding,(source = 'CAPTURE' AND recording_id IS NOT NULL AND connection_id = '' AND bucket = '' AND prefix = '' AND episodes = 1) OR (source = 'KODO' AND recording_id IS NULL) OR (source = 'UNBOUND' AND recording_id IS NULL AND episodes IS NULL AND connection_id = '' AND bucket = '' AND prefix = '')"`
	Episodes     *int       `gorm:"column:episodes;check:pilas_dataset_episode_count,episodes > 0"`
	WorkspaceID  string     `gorm:"column:workspace_id;type:text;primaryKey;not null;uniqueIndex:pilas_datasets_unique_name,priority:1;uniqueIndex:pilas_recording_link,priority:1;index:pilas_dataset_created,priority:1"`
	ID           string     `gorm:"column:id;type:text;primaryKey;not null;index:pilas_dataset_created,priority:3,sort:desc"`
	Name         string     `gorm:"column:name;type:text;not null;uniqueIndex:pilas_datasets_unique_name,expression:lower(name),priority:2"`
	DisplayName  string     `gorm:"column:display_name;type:text;not null"`
	Format       string     `gorm:"column:format;type:text;not null;check:pilas_recording_format,(source = 'CAPTURE' AND format = 'LEROBOT_V3') OR (source = 'KODO' AND format = 'LEROBOT_V3') OR (source = 'UNBOUND' AND format IN ('LEROBOT_V3',''))"`
	ConnectionID string     `gorm:"column:connection_id;type:text;not null"`
	Bucket       string     `gorm:"column:bucket;type:text;not null"`
	Prefix       string     `gorm:"column:prefix;type:text;not null"`
}

// TableName 返回 pilas_datasets 表名。
func (Dataset) TableName() string {
	return "pilas_datasets"
}
