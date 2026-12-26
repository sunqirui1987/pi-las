package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"gorm.io/gorm"
)

// OperatorDirectory 只从公开版本读取目录，不读取私有算子配置。
type OperatorDirectory struct {
	database *Database
}

// NewOperatorDirectory 注入共享 PostgreSQL 连接。
func NewOperatorDirectory(database *Database) *OperatorDirectory {
	return &OperatorDirectory{database: database}
}

// operatorListing 只投影发布键和公开声明。
type operatorListing struct {
	OperatorID string
	Version    string
	Public     json.RawMessage
}

// ProjectVersions 读取一个项目的上架声明；客户列表仅需要每个算子的最新版本。
func (r *OperatorDirectory) ProjectVersions(ctx context.Context, project string, allVersions bool) ([]operator.Version, error) {
	projection := "operator_id, version, public"
	// 只请求最新版本时由 PostgreSQL DISTINCT ON 按登记时间选取。
	if !allVersions {
		projection = "DISTINCT ON (operator_id) " + projection
	}
	rows := []operatorListing{}
	query, err := currentOperatorVersions(r.database.Session(ctx).Model(&entity.OperatorVersion{}), "")
	if err != nil {
		return nil, err
	}
	err = query.Select(projection).Where("project = ?", project).
		Order("operator_id, created_at DESC, version DESC").Find(&rows).Error
	if err != nil {
		return nil, databaseError("查询公开算子目录", err)
	}
	entries := make([]operator.Version, 0, len(rows))
	for _, row := range rows {
		version, err := decodeOperatorVersion(row.OperatorID, row.Version, row.Public)
		if err != nil {
			return nil, err
		}
		entries = append(entries, version)
	}
	return entries, nil
}

// LookupVersion 只读取当前项目可见的完整版本。
func (r *OperatorDirectory) LookupVersion(ctx context.Context, project, id, version string) (operator.Version, error) {
	var row entity.OperatorVersion
	query, err := currentOperatorVersions(r.database.Session(ctx).Model(&entity.OperatorVersion{}), "")
	if err != nil {
		return operator.Version{}, err
	}
	err = query.Select("operator_id", "version", "public").
		Where("project = ? AND operator_id = ? AND version = ?", project, id, version).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return operator.Version{}, domain.Problem("NOT_FOUND", "operator_id", "算子版本不存在")
	}
	if err != nil {
		return operator.Version{}, databaseError("读取公开算子版本", err)
	}
	return decodeOperatorVersion(row.OperatorID, row.Version, row.Public)
}

// currentOperatorVersions 用 PostgreSQL JSONB 精确比较，在选取最新版本和分页前限定当前业务目录契约。
// qualifier 只接收本包写死的空前缀或版本表别名，不包含外部输入。
func currentOperatorVersions(query *gorm.DB, qualifier string) (*gorm.DB, error) {
	port, err := json.Marshal(operator.DatasetPort())
	if err != nil {
		return nil, errors.New("无法构造数据集端口查询")
	}
	column := qualifier + "public"
	common := qualifier + "common"
	return query.
		Where(common+" = ?", true).
		Where(column+" ->> 'source' = ?", "PLATFORM").
		Where(column+" -> 'inputs' = jsonb_build_object('input', ?::jsonb)", string(port)).
		Where(column+" -> 'outputs' = jsonb_build_object('output', ?::jsonb)", string(port)), nil
}

// decodeOperatorVersion 只映射公开声明字段，以持久化键作为标识和版本。
func decodeOperatorVersion(id, version string, body []byte) (operator.Version, error) {
	var result operator.Version
	if err := json.Unmarshal(body, &result); err != nil {
		return result, errors.New("公开算子声明无法解析")
	}
	result.ID = id
	result.Version = version
	if result.Source != "PLATFORM" || !result.HasDatasetPorts() {
		return operator.Version{}, domain.Problem("NOT_FOUND", "operator_id", "算子版本不存在")
	}
	return result, nil
}
