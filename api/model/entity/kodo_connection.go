package entity

// KodoConnection 保存工作台目录授权，凭证只保存密文。
type KodoConnection struct {
	ID           string `gorm:"column:id;type:text;primaryKey;uniqueIndex:pilas_kodo_workspace_connection,priority:2"`
	WorkspaceID  string `gorm:"column:workspace_id;type:text;not null;uniqueIndex:pilas_kodo_workspace_connection,priority:1"`
	Bucket       string `gorm:"column:bucket;type:text;not null"`
	Prefix       string `gorm:"column:prefix;type:text;not null"`
	ListOrigin   string `gorm:"column:list_origin;type:text;not null"`
	StatOrigin   string `gorm:"column:stat_origin;type:text;not null"`
	UploadOrigin string `gorm:"column:upload_origin;type:text;not null;default:''"`
	S3Endpoint   string `gorm:"column:s3_endpoint;type:text;not null;default:''"`
	// DownloadDomain 保存空间绑定的 HTTP 或 HTTPS 下载域名。
	DownloadDomain string `gorm:"column:download_domain;type:text;not null"`
	Credentials    []byte `gorm:"column:credentials;type:bytea;not null"`
	ResultOnly     bool   `gorm:"column:result_only;type:boolean;not null;default:false"`
	Disabled       bool   `gorm:"column:disabled;not null;default:false"`
}

// TableName 返回 Kodo 授权表。
func (KodoConnection) TableName() string {
	return "pilas_kodo_connections"
}
