// 本文件负责录制授权、分片索引与原子检查点，所有写操作复用回执事务。
package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CaptureRepository 在同一工作台内按设备授权或发起成员隔离记录。
type CaptureRepository struct {
	database *Database
}

// NewCaptureRepository 使用网关已检查的工作台数据库。
func NewCaptureRepository(database *Database) *CaptureRepository {
	return &CaptureRepository{database: database}
}

// DeviceIdentity 只信任仍启用成员的未过期授权。
func (r *CaptureRepository) DeviceIdentity(ctx context.Context, actor auth.Identity, id string) (auth.Identity, error) {
	db := r.database.Session(ctx)
	enabled := db.Model(&entity.User{}).Select("id").Where("disabled = ?", false)
	var row entity.Capture
	err := db.Select("id", "workspace_id").Where("workspace_id = ? AND id = ? AND plan IS NULL AND api_key_id = ? AND expires_at > ? AND owner IN (?)", actor.WorkspaceID, id, actor.Subject, time.Now(), enabled).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.Identity{}, notFound("recording_id")
	}
	if err != nil {
		return auth.Identity{}, databaseError("校验设备授权", err)
	}
	return auth.Identity{
		Kind:        auth.Device,
		Subject:     row.ID,
		WorkspaceID: row.WorkspaceID,
		DeviceKeyID: actor.Subject,
	}, nil
}

// BindCapture 允许本人恢复未过期的 API 上传。换绑不会重置进度或延长时间。
func (r *CaptureRepository) BindCapture(ctx context.Context, actor auth.Identity, id, keyID string) error {
	result := r.database.Session(ctx).Model(&entity.Capture{}).
		Where("workspace_id = ? AND owner = ? AND id = ?", actor.WorkspaceID, actor.Subject, id).
		Where("plan IS NULL AND state IN ? AND expires_at > ?", []string{"WAITING", "RECEIVING"}, time.Now()).
		Update("api_key_id", keyID)
	if result.Error != nil {
		return databaseError("关联录制 API Key", result.Error)
	}
	if result.RowsAffected != 1 {
		return notFound("recording_id")
	}
	return nil
}

// CreateCapture 锁定发起人以串行检查个人保留限额，避免并发绕过。
func (r *CaptureRepository) CreateCapture(ctx context.Context, row *entity.Capture) error {
	db := r.database.Session(ctx)
	var user entity.User
	err := db.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND disabled = ?", row.Owner, false).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.InvalidClientToken()
	}
	if err != nil {
		return databaseError("复核采集成员", err)
	}
	var count int64
	if err := db.Model(&entity.Capture{}).Where("workspace_id = ? AND owner = ?", row.WorkspaceID, row.Owner).Count(&count).Error; err != nil {
		return databaseError("检查录制数量", err)
	}
	if count >= 32 {
		return domain.Problem("DATASET_LIMIT", "", "每人最多保留 32 条采集记录，请先下载并清理不需要的记录")
	}
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
	if result.Error != nil {
		return databaseError("创建采集授权", result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "", "该授权已存在，请刷新列表")
	}
	return nil
}

// Captures 只列出成员自己的录制，不查询凭证摘要及原件。
func (r *CaptureRepository) Captures(ctx context.Context, actor auth.Identity) ([]entity.Capture, error) {
	var rows []entity.Capture
	err := r.database.Session(ctx).Omit("declaration").Where("workspace_id = ? AND owner = ?", actor.WorkspaceID, actor.Subject).Order("created_at DESC").Find(&rows).Error
	if err != nil {
		return nil, databaseError("列出个人采集记录", err)
	}
	return rows, nil
}

// DeleteCapture 在回执事务内撤销授权并级联清理该成员的原始分片。
func (r *CaptureRepository) DeleteCapture(ctx context.Context, actor auth.Identity, id string) error {
	result := r.database.Session(ctx).Where("workspace_id = ? AND owner = ? AND id = ?", actor.WorkspaceID, actor.Subject, id).Delete(&entity.Capture{})
	if result.Error != nil {
		var pg *pgconn.PgError
		if errors.As(result.Error, &pg) && pg.Code == "23503" {
			return domain.Problem("CONFLICT", "", "该原件仍被共享数据集引用，无法删除")
		}
		return databaseError("清理设备录制", result.Error)
	}
	if result.RowsAffected != 1 {
		return notFound("id")
	}
	return nil
}

// Recording 读取本人已封存的原件，或在设备操作时锁住对应录制复核授权。
func (r *CaptureRepository) Recording(ctx context.Context, actor auth.Identity, id string) (entity.Capture, error) {
	db := r.database.Session(ctx)
	query := db.Where("workspace_id = ? AND id = ?", actor.WorkspaceID, id)
	if actor.Kind == auth.Device {
		enabled := db.Model(&entity.User{}).Select("id").Where("disabled = ?", false)
		query = query.Where("id = ? AND expires_at > ? AND owner IN (?)", actor.Subject, time.Now(), enabled)
		if actor.DeviceKeyID != "" {
			query = query.Where("plan IS NULL AND api_key_id = ?", actor.DeviceKeyID)
		} else {
			query = query.Where("plan IS NOT NULL")
		}
		if r.database.InTransaction(ctx) {
			query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		}
	} else {
		query = query.Where("owner = ? AND state = ?", actor.Subject, "SEALED")
	}
	var row entity.Capture
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, notFound("id")
	}
	if err != nil {
		return row, databaseError("读取设备录制", err)
	}
	return row, nil
}

// SaveCapture 持有录制行锁后只提交预期状态的检查点。
func (r *CaptureRepository) SaveCapture(ctx context.Context, row entity.Capture, previous string) error {
	result := r.database.Session(ctx).Model(&entity.Capture{}).Where("workspace_id = ? AND id = ? AND state = ? AND expires_at > ?", row.WorkspaceID, row.ID, previous, time.Now()).
		Select("device", "started_at", "duration_ns", "state", "capture_id", "declaration", "manifest", "parts", "bytes").Updates(row)
	if result.Error != nil {
		return databaseError("提交录制检查点", result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "", "录制状态已变化或授权已过期")
	}
	return nil
}

// Parts 按通道和片号读取小型索引，查询状态与封存均不加载媒体。
func (r *CaptureRepository) Parts(ctx context.Context, row entity.Capture) ([]entity.CapturePart, error) {
	var parts []entity.CapturePart
	err := r.database.Session(ctx).Where("workspace_id = ? AND recording_id = ?", row.WorkspaceID, row.ID).Order("channel, seq").Find(&parts).Error
	if err != nil {
		return nil, databaseError("查询录制分片索引", err)
	}
	return parts, nil
}

// AddPart 与录制进度在同一事务内落盘，复合主键阻止覆盖。
func (r *CaptureRepository) AddPart(ctx context.Context, part *entity.CapturePart) error {
	if err := r.database.Session(ctx).Create(part).Error; err != nil {
		return databaseError("写入录制分片", err)
	}
	return nil
}

// SharedRecording 仅允许通过同一工作台仍存在的共享登记读取原件。
func (r *CaptureRepository) SharedRecording(ctx context.Context, workspace, id string) (entity.Capture, error) {
	db := r.database.Session(ctx)
	reference := db.Model(&entity.Dataset{}).Select("recording_id").Where("workspace_id = ? AND id = ? AND source = ?", workspace, id, "CAPTURE")
	var row entity.Capture
	err := db.Where("workspace_id = ? AND state = ? AND id IN (?)", workspace, "SEALED", reference).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, notFound("dataset_id")
	}
	if err != nil {
		return row, databaseError("读取共享录制引用", err)
	}
	return row, nil
}

// Control 将成员请求与订阅归属、授权到期及当前状态一起裁决，网关按租约读取停止意图。
func (r *CaptureRepository) Control(ctx context.Context, actor auth.Identity, id, from, to string) error {
	result := r.database.Session(ctx).Model(&entity.Capture{}).
		Where("workspace_id = ? AND owner = ? AND id = ?", actor.WorkspaceID, actor.Subject, id).
		Where("plan IS NOT NULL AND state = ? AND expires_at > ?", from, time.Now()).Update("state", to)
	if result.Error != nil {
		return databaseError("提交接收器启停请求", result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "", "授权过期或当前接收器状态不允许该操作")
	}
	return nil
}

// Registered 按本人的录制集合查询有效共享引用，避免已登记条目再次提交。
func (r *CaptureRepository) Registered(ctx context.Context, actor auth.Identity) (map[string]string, error) {
	db := r.database.Session(ctx)
	ids := db.Model(&entity.Capture{}).Select("id").Where("workspace_id = ? AND owner = ?", actor.WorkspaceID, actor.Subject)
	var rows []entity.Dataset
	err := db.Select("id", "recording_id").Where("workspace_id = ? AND recording_id IN (?)", actor.WorkspaceID, ids).Find(&rows).Error
	if err != nil {
		return nil, databaseError("查询录制的共享引用", err)
	}
	registered := make(map[string]string, len(rows))
	for _, row := range rows {
		registered[*row.RecordingID] = row.ID
	}
	return registered, nil
}
