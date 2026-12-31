// 本文件保存成员创建的单次设备授权与传输检查点，凭证只保留摘要。
package entity

import "time"

// Capture 通过工作台和服务端编号限定每次录制，现场编号只在授权内唯一。
type Capture struct {
	Device      string     `gorm:"column:device;type:text;not null;default:''"`
	StartedAt   *time.Time `gorm:"column:started_at;type:timestamptz"`
	DurationNS  *int64     `gorm:"column:duration_ns;type:bigint;check:pilas_capture_duration,duration_ns > 0"`
	Plan        []byte     `gorm:"column:plan;type:bytea"`
	Failure     string     `gorm:"column:failure;type:text;not null;default:''"`
	LeaseUntil  *time.Time `gorm:"column:lease_until;type:timestamptz"`
	WorkspaceID string     `gorm:"column:workspace_id;type:text;primaryKey;not null;uniqueIndex:pilas_capture_token,priority:1;index:pilas_capture_owner,priority:1"`
	ID          string     `gorm:"column:id;type:text;primaryKey;not null"`
	Owner       string     `gorm:"column:owner;type:text;not null;index:pilas_capture_owner,priority:2"`
	Digest      string     `gorm:"column:digest;type:text;not null;uniqueIndex:pilas_capture_token,priority:2"`
	Name        string     `gorm:"column:name;type:text;not null"`
	State       string     `gorm:"column:state;type:text;not null;check:pilas_capture_state,state IN ('WAITING','STARTING','LAUNCHING','FAILED','RECEIVING','STOPPING','SEALED','ABORTED')"`
	CaptureID   string     `gorm:"column:capture_id;type:text;not null"`
	Declaration []byte     `gorm:"column:declaration;type:bytea"`
	Manifest    []byte     `gorm:"column:manifest;type:bytea"`
	Parts       int        `gorm:"column:parts;type:bigint;not null;check:pilas_capture_count,parts BETWEEN 0 AND 4096"`
	Bytes       int64      `gorm:"column:bytes;type:bigint;not null;check:pilas_capture_bytes,bytes BETWEEN 0 AND 268435456"`
	ExpiresAt   time.Time  `gorm:"column:expires_at;type:timestamptz;not null"`
	CreatedAt   time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	User        User       `gorm:"foreignKey:Owner;references:ID;constraint:OnDelete:RESTRICT"`
}

// TableName 返回设备录制表。
func (Capture) TableName() string {
	return "pilas_captures"
}
