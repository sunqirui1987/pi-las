package store

import (
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"gorm.io/gorm/clause"
)

// RegisterVersion 提交固定版本与私有配置；任一插入失败同时撤销前面的写入。
func (r *OperatorDirectory) RegisterVersion(ctx context.Context, project, author string, version operator.Version, config operator.InvocationConfig) error {
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		if err := r.lockOperatorVersion(ctx, project, version.ID, version.Version); err != nil {
			return err
		}
		var reserved int64
		err := r.database.Session(ctx).Model(&entity.AgentRegistration{}).
			Where("project = ? AND operator_id = ? AND version = ?", project, version.ID, version.Version).Count(&reserved).Error
		if err != nil {
			return databaseError("查询智能体登记预约", err)
		}
		if reserved != 0 {
			return domain.Problem("CONFLICT", "version", "该版本已用于AI智能体登记")
		}
		return r.insertVersion(ctx, project, author, version, config)
	})
}

// insertVersion 在调用方事务内保存公开声明与私有配置，不进行外部调用。
func (r *OperatorDirectory) insertVersion(ctx context.Context, project, author string, version operator.Version, config operator.InvocationConfig) error {
	if version.Source != "PLATFORM" || !version.HasDatasetPorts() {
		return domain.Problem("INVALID_INPUT", "ports", "业务算子必须使用平台数据集输入和输出契约")
	}
	public, err := json.Marshal(version)
	if err != nil {
		return err
	}
	private, err := json.Marshal(config)
	if err != nil {
		return err
	}
	tx := r.database.Session(ctx)
	row := entity.OperatorVersion{
		Project:    project,
		OperatorID: version.ID,
		Version:    version.Version,
		CreatedBy:  &author,
		Common:     true,
		Public:     public,
	}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if result.Error != nil {
		return databaseError("登记公开算子版本", result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "version", "该算子版本已登记，请使用新版本号")
	}
	settings := entity.OperatorConfig{
		Project:    project,
		OperatorID: version.ID,
		Version:    version.Version,
		Endpoint:   private,
	}
	if err := tx.Create(&settings).Error; err != nil {
		return databaseError("保存私有算子配置", err)
	}
	return nil
}
