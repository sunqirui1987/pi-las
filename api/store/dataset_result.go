// 本文件在运行结算事务中登记固定结果。
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InsertWorkflowResult 在共享事务中写入目录和固定索引；任一失败则均不生效。
func (r *DatasetRepository) InsertWorkflowResult(ctx context.Context, workspace string, item dataset.Dataset, snapshot dataset.ResultSnapshot) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("结果数据集必须在运行结算事务中登记")
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if err := r.InsertDataset(ctx, workspace, item); err != nil {
		return err
	}
	row := entity.DatasetResult{WorkspaceID: workspace, DatasetID: item.ID, Snapshot: payload}
	return databaseError("写入固定录制索引", r.database.Session(ctx).Create(&row).Error)
}

// CheckWorkflowBinding 锁定本工作台的输入登记直到提交，阻止并发换绑。
func (r *DatasetRepository) CheckWorkflowBinding(ctx context.Context, workspace, id string, location storage.Location) error {
	if !r.database.InTransaction(ctx) {
		return errors.New("录制绑定校验需要业务事务")
	}
	if err := lockRecordingRoot(readableKodoConnections(ctx, r.database.Session(ctx), workspace), location); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return storage.NoReadRoute()
		}
		return err
	}
	var row entity.Dataset
	err := r.datasetDirectory(ctx, workspace).Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound("dataset_id")
	}
	if err != nil {
		return databaseError("复核输入目录绑定", err)
	}
	if datasetFromEntity(row).Location != location {
		return domain.Problem("INPUT_REVISION_CHANGED", "dataset_id", "输入数据集目录已换绑，请重新发起")
	}
	return nil
}

// resultIDs 限制删除与换绑只作用于普通录制。
func (r *DatasetRepository) resultIDs(ctx context.Context, workspace string) *gorm.DB {
	return r.database.Session(ctx).Model(&entity.DatasetResult{}).Where("workspace_id = ?", workspace).Select("dataset_id")
}

// attachResult 区分录制与结果数据集，只有详情读取固定索引。
func (r *DatasetRepository) attachResult(ctx context.Context, workspace string, item dataset.Dataset) (dataset.Dataset, error) {
	var row entity.DatasetResult
	err := r.database.Session(ctx).Where("workspace_id = ? AND dataset_id = ?", workspace, item.ID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return item, nil
	}
	if err != nil {
		return item, databaseError("读取数据集结果索引", err)
	}
	var result dataset.ResultSnapshot
	if err := json.Unmarshal(row.Snapshot, &result); err != nil {
		return item, err
	}
	item.Result = &result
	item.IsResult = true
	return item, nil
}
