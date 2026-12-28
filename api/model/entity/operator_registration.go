// 本文件只记录发布到了工作空间的算子 ID，定义及实现由代码注册。
package entity

// OperatorRegistration 将算子 ID 登记到共享工作台。
type OperatorRegistration struct {
	WorkspaceID string `gorm:"column:workspace_id;type:text;primaryKey;not null"`
	OperatorID  string `gorm:"column:operator_id;type:text;primaryKey;not null"`
}

// TableName 返回算子登记表。
func (OperatorRegistration) TableName() string {
	return "pilas_operators"
}
