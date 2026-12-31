// 本文件只记录云端容器的来源。同一工作台一次登记的完整修订有且仅有一个原件。
package entity

// Recording 按目录预检修订标识不可变的源清单，换绑不改变已有产物的出处。
type Recording struct {
	WorkspaceID  string `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	ID           string `gorm:"column:revision;type:text;primaryKey;not null"`
	Format       string `gorm:"column:format;type:text;not null;check:pilas_input_format,format IN ('MCAP','SQLITE3','ROSBAG1','HDF5')"`
	ConnectionID string `gorm:"column:connection_id;type:text;not null"`
	Bucket       string `gorm:"column:bucket;type:text;not null"`
	Prefix       string `gorm:"column:prefix;type:text;not null"`
}

// TableName 返回原始录制表。
func (Recording) TableName() string {
	return "pilas_recordings"
}
