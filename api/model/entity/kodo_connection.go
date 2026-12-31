package entity

// KodoConnection 保存工作台目录授权，凭证只保存密文。
type KodoConnection struct {
	ID          string `gorm:"column:id;type:text;primaryKey;uniqueIndex:pilas_kodo_workspace_connection,priority:2"`
	WorkspaceID string `gorm:"column:workspace_id;type:text;not null;uniqueIndex:pilas_kodo_workspace_connection,priority:1"`
	Bucket      string `gorm:"column:bucket;type:text;not null"`
	Prefix      string `gorm:"column:prefix;type:text;not null"`
	Purpose     string `gorm:"column:purpose;type:text;not null;default:recording;check:pilas_kodo_purpose,purpose = 'recording' OR (purpose = 'result' AND s3_endpoint <> '' AND download_domain = '')"`
	ListOrigin  string `gorm:"column:list_origin;type:text;not null"`
	StatOrigin  string `gorm:"column:stat_origin;type:text;not null"`
	S3Endpoint  string `gorm:"column:s3_endpoint;type:text;not null;default:''"`
	// DownloadDomain 保留控制台录制预览的访问域名，后台对象传输使用 S3Endpoint。
	DownloadDomain string `gorm:"column:download_domain;type:text;not null"`
	Credentials    []byte `gorm:"column:credentials;type:bytea;not null"`
	Disabled       bool   `gorm:"column:disabled;not null;default:false"`
}

// TableName 返回 Kodo 授权表。
func (KodoConnection) TableName() string {
	return "pilas_kodo_connections"
}
