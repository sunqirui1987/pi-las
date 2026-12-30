// 本文件定义工作台共享的火山数据湖连接。
package entity

// LASConnection 按工作台保存凭证和执行修订。
type LASConnection struct {
	WorkspaceID string `gorm:"column:workspace_id;type:text;primaryKey;check:pilas_las_connection_workspace,workspace_id = 'workspace'"`
	Credentials []byte `gorm:"column:credentials;type:bytea;not null"`
	Revision    string `gorm:"column:revision;type:text;not null"`
	// SealID 参与密文认证，沿用已绑定密文的物理列名，不用作执行修订。
	SealID string `gorm:"column:ark_revision;type:text;not null"`
}

// TableName 返回火山数据湖连接表名。
func (LASConnection) TableName() string {
	return "pilas_las_connections"
}
