// 本文件登记采集封存生成的只读文件，按录制复合外键隔离并级联清理。
package entity

// CaptureFile 保存 LeRobot 相对路径、可独立核对的修订与云端引用。
type CaptureFile struct {
	// CloudFile 固定不可变对象和内容摘要。
	CloudFile   `gorm:"embedded"`
	WorkspaceID string `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	RecordingID string `gorm:"column:recording_id;type:text;primaryKey;not null"`
	Path        string `gorm:"column:path;type:text;primaryKey;not null"`

	Recording Capture `gorm:"foreignKey:WorkspaceID,RecordingID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
}

// TableName 返回采集文件表。
func (CaptureFile) TableName() string { return "pilas_capture_files" }
