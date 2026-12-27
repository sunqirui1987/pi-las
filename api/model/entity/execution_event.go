// 本文件保存管理员独立测试的有序诊断事件。
package entity

import "time"

// ExecutionEvent 按运行隔离，只记录阶段代码、时间及可公开的数字诊断。
type ExecutionEvent struct {
	WorkspaceID string        `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	RunID       string        `gorm:"column:run_id;type:text;primaryKey;not null"`
	Sequence    int           `gorm:"column:sequence;type:integer;primaryKey;autoIncrement:false;not null"`
	Code        string        `gorm:"column:code;type:text;not null"`
	At          time.Time     `gorm:"column:at;type:timestamptz;not null"`
	Episode     *int64        `gorm:"column:episode;type:bigint"`
	HTTPStatus  int           `gorm:"column:http_status;type:integer;not null;default:0"`
	Run         *ExecutionRun `gorm:"belongsTo:1;foreignKey:WorkspaceID,RunID;references:WorkspaceID,ID;constraint:pilas_execution_event_fk,OnDelete:CASCADE"`
}

// TableName 返回独立测试的诊断表名。
func (ExecutionEvent) TableName() string {
	return "pilas_execution_events"
}
