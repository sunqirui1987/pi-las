// 本文件定义三个文件索引表共用的列，不单独建表。
package entity

// CloudFile 只保存对象的授权根、相对键与校验信息。对象正文由七牛保管。
type CloudFile struct {
	ConnectionID string `gorm:"column:connection_id;type:text;not null"`
	Bucket       string `gorm:"column:bucket;type:text;not null"`
	Prefix       string `gorm:"column:prefix;type:text;not null"`
	ObjectKey    string `gorm:"column:object_key;type:text;not null"`
	Size         int64  `gorm:"column:size;type:bigint;not null;check:size > 0"`
	Digest       string `gorm:"column:digest;type:text;not null;check:length(digest) = 64"`
}
