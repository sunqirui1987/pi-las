// 本文件仅将通过真实数据集测试的精确登记版本开放给正式运行。
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Activate 与调用方的成功测试状态同事务提交。
func (r *OperatorDirectory) Activate(ctx context.Context, project, id, version string) error {
	return r.database.Transaction(ctx, func(tx context.Context) error {
		return activateOperator(tx, r.database.Session(tx), project, id, version, operator.APIKind)
	})
}

// activateOperator 锁住当前契约的精确版本，只更新可用状态，不改变声明或绑定。
func activateOperator(ctx context.Context, db *gorm.DB, project, id, version, kind string) error {
	if project != domain.WorkspaceID {
		return notFound("operator_id")
	}
	db = db.WithContext(ctx)
	var row struct {
		Public   json.RawMessage
		Endpoint json.RawMessage
	}
	query, err := currentOperatorVersions(db.Model(&entity.OperatorVersion{}).Table("pilas_operator_versions AS v"), "v.")
	if err != nil {
		return err
	}
	exact := "project = ? AND operator_id = ? AND version = ?"
	qualifiedExact := "v.project = ? AND v.operator_id = ? AND v.version = ?"
	err = query.Select("v.public, c.endpoint").
		Joins("JOIN pilas_operator_configs AS c ON (c.project, c.operator_id, c.version) = (v.project, v.operator_id, v.version)").
		Where(qualifiedExact, project, id, version).
		Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "v"}}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound("operator_id")
	}
	if err != nil {
		return databaseError("锁定待开放算子版本", err)
	}
	value, err := decodeOperatorVersion(id, version, row.Public)
	if err != nil {
		return err
	}
	var config operator.InvocationConfig
	if err := json.Unmarshal(row.Endpoint, &config); err != nil {
		return errors.New("算子配置无法解析")
	}
	if !matchesActivationKind(value, config, kind) {
		return notFound("operator_id")
	}
	if value.Availability == "AVAILABLE" {
		return nil
	}
	value.Availability = "AVAILABLE"
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	result := db.Model(&entity.OperatorVersion{}).Where(exact, project, id, version).Update("public", json.RawMessage(body))
	if result.Error != nil {
		return databaseError("开放算子版本", result.Error)
	}
	if result.RowsAffected != 1 {
		return notFound("operator_id")
	}
	return nil
}

// matchesActivationKind 要求独立测试和版本服务属于同一种执行路径。
func matchesActivationKind(value operator.Version, config operator.InvocationConfig, kind string) bool {
	if config.Kind != kind {
		return false
	}
	switch kind {
	case operator.APIKind:
		_, err := operator.DatasetInvokeURL(config.BaseURL)
		return value.Category == operator.APICategory && err == nil
	case operator.ManagedAgentKind:
		return value.Category == operator.ManagedAgentCategory && completeManagedBinding(config)
	default:
		return false
	}
}

// completeManagedBinding 要求开放时仍保有登记测试使用的精确托管模型绑定。
func completeManagedBinding(config operator.InvocationConfig) bool {
	return config.Kind == operator.ManagedAgentKind && config.AgentID != "" && config.AgentVersion > 0 &&
		config.EnvironmentID != "" && config.Prompt != ""
}
