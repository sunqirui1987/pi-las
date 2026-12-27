package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"gorm.io/gorm"
)

// InsertSnapshot 固定录制位置与完整成员。工作台复合外键阻止跨工作台引用数据集。
func (r *DatasetRepository) InsertSnapshot(ctx context.Context, workspaceID string, snapshot dataset.Snapshot) error {
	payload, err := json.Marshal(snapshotPayload{Members: snapshot.Members, Objects: snapshot.Objects})
	if err != nil {
		return fmt.Errorf("编码输入快照成员: %w", err)
	}
	row := entity.Snapshot{
		WorkspaceID:  workspaceID,
		ID:           snapshot.ID,
		DatasetID:    snapshot.DatasetID,
		ConnectionID: snapshot.Location.ConnectionID,
		Bucket:       snapshot.Location.Bucket,
		Prefix:       snapshot.Location.Prefix,
		Members:      payload,
	}
	if err := r.database.Session(ctx).Create(&row).Error; err != nil {
		return databaseError("插入输入快照", err)
	}
	return nil
}

// Snapshot 从所属工作台恢复固定清单，清单损坏时不以空输入继续执行。
func (r *DatasetRepository) Snapshot(ctx context.Context, workspaceID, snapshotID string) (dataset.Snapshot, error) {
	var row entity.Snapshot
	err := r.database.Session(ctx).Where("workspace_id = ? AND id = ?", workspaceID, snapshotID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dataset.Snapshot{}, notFound("snapshot_id")
	}
	if err != nil {
		return dataset.Snapshot{}, databaseError("读取输入快照", err)
	}
	var payload snapshotPayload
	if err := json.Unmarshal(row.Members, &payload); err != nil || payload.Members == nil || payload.Objects == nil {
		return dataset.Snapshot{}, errors.New("输入快照成员不是有效清单")
	}
	return dataset.Snapshot{ID: row.ID, DatasetID: row.DatasetID, Location: snapshotLocation(row), Members: payload.Members, Objects: payload.Objects}, nil
}

// snapshotPayload 在既有 JSONB 列中固定完整目录对象和解析后的 Episode 索引。
type snapshotPayload struct {
	Members []dataset.Sample `json:"members"`
	Objects []kodo.Object    `json:"objects"`
}

// snapshotLocation 只从不可变快照恢复位置，不读取可编辑的登记。
func snapshotLocation(row entity.Snapshot) kodo.Location {
	return kodo.Location{ConnectionID: row.ConnectionID, Bucket: row.Bucket, Prefix: row.Prefix}
}
