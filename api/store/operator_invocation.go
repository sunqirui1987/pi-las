// 本文件仅为已授权执行读取固定版本的私有调用配置。
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"gorm.io/gorm"
)

// Invocation 按固定工作空间读取当前业务版本的私有配置，不回退到旧记录。
func (r *OperatorDirectory) Invocation(ctx context.Context, project, id, version string) (operator.Version, operator.InvocationConfig, error) {
	var row struct {
		Public   json.RawMessage
		Endpoint json.RawMessage
	}
	var config operator.InvocationConfig
	query, scopeErr := currentOperatorVersions(r.database.Session(ctx).Model(&entity.OperatorVersion{}).Table("pilas_operator_versions AS v"), "v.")
	if scopeErr != nil {
		return operator.Version{}, config, scopeErr
	}
	query = query.
		Select("v.public, c.endpoint").
		Joins("JOIN pilas_operator_configs AS c ON (c.project, c.operator_id, c.version) = (v.project, v.operator_id, v.version)").
		Where("v.project = ? AND v.operator_id = ? AND v.version = ?", project, id, version)
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return operator.Version{}, config, notFound("operator_id")
	}
	if err != nil {
		return operator.Version{}, config, databaseError("读取模型算子配置", err)
	}
	public, err := decodeOperatorVersion(id, version, row.Public)
	if err != nil {
		return operator.Version{}, config, err
	}
	if err := json.Unmarshal(row.Endpoint, &config); err != nil {
		return operator.Version{}, operator.InvocationConfig{}, errors.New("模型算子配置无法解析")
	}
	return public, config, nil
}
