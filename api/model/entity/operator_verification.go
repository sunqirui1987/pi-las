// 本文件只保存代码算子的测试通过状态，不登记算子定义。
package entity

// OperatorVerification 关联一个精确算子版本与成功测试时使用的连接修订，本地算子的修订为空。
type OperatorVerification struct {
	WorkspaceID        string `gorm:"column:workspace_id;type:text;primaryKey"`
	OperatorID         string `gorm:"column:operator_id;type:text;primaryKey"`
	Version            string `gorm:"column:version;type:text;primaryKey"`
	ConnectionRevision string `gorm:"column:connection_revision;type:text;not null"`
}

// TableName 返回代码算子测试通过记录表名。
func (OperatorVerification) TableName() string {
	return "pilas_operator_verifications"
}
