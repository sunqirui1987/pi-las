// 本文件保存可独立重传的设备分片与核对信息。
package entity

// CapturePart 保留规范化原始报文，清单校验只读取索引字段。
type CapturePart struct {
	WorkspaceID string  `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	RecordingID string  `gorm:"column:recording_id;type:text;primaryKey;not null"`
	Channel     string  `gorm:"column:channel;type:text;primaryKey;not null"`
	Seq         int     `gorm:"column:seq;type:bigint;primaryKey;autoIncrement:false;not null;check:pilas_capture_seq,seq BETWEEN 0 AND 4095"`
	StartNS     int64   `gorm:"column:start_ns;type:bigint;not null"`
	EndNS       int64   `gorm:"column:end_ns;type:bigint;not null;check:pilas_capture_time,end_ns > start_ns AND start_ns >= 0"`
	Samples     int     `gorm:"column:samples;type:bigint;not null;check:pilas_capture_samples,samples > 0"`
	Digest      string  `gorm:"column:digest;type:text;not null"`
	Payload     []byte  `gorm:"column:payload;type:bytea;not null"`
	Recording   Capture `gorm:"foreignKey:WorkspaceID,RecordingID;references:WorkspaceID,ID;constraint:OnDelete:CASCADE"`
}

// TableName 返回设备分片表。
func (CapturePart) TableName() string {
	return "pilas_capture_parts"
}
