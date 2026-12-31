// 本文件处理幂等回执的预约、重放和到期回收，业务历史独立保留。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// receiptLifetime 是成功写操作的重放窗口。
const receiptLifetime = 24 * time.Hour

// receiptKeyCondition 对应回执复合主键。
const receiptKeyCondition = "workspace_id = ? AND subject = ? AND operation = ? AND key = ?"

// ReceiptRepository 将操作结果和业务写入提交在同一个事务中。
type ReceiptRepository struct {
	database *Database
}

// NewReceiptRepository 注入业务仓储共用的数据库事务边界。
func NewReceiptRepository(database *Database) *ReceiptRepository {
	return &ReceiptRepository{database: database}
}

// Replay 只读取已提交的成功回执。尚未提交或已过期时返回 nil，不创建记录。
func (r *ReceiptRepository) Replay(ctx context.Context, workspaceID, subject, operation, key, digest string) (json.RawMessage, error) {
	var saved entity.Receipt
	err := r.database.Session(ctx).Where(receiptKeyCondition, workspaceID, subject, operation, key).
		Where("expires_at > ?", time.Now()).Take(&saved).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, databaseError("查询已提交的幂等回执", err)
	}
	return replayResponse(saved, digest)
}

// replayResponse 拒绝相同作用域内的同键异参。
func replayResponse(saved entity.Receipt, digest string) (json.RawMessage, error) {
	if saved.Digest != digest {
		return nil, domain.Problem("CONFLICT", "Idempotency-Key", "该幂等键已经用于不同的请求")
	}
	return saved.Response, nil
}

// lockReceipt 在同一事务中预约并锁定回执。清理可能在插入冲突与加锁之间删除过期行，
// 此时只重复预约，绝不重放业务回调。
func lockReceipt(tx *gorm.DB, identity entity.Receipt) (entity.Receipt, error) {
	for {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&identity).Error; err != nil {
			return entity.Receipt{}, databaseError("预约幂等键", err)
		}
		var saved entity.Receipt
		err := tx.Where(receiptKeyCondition, identity.WorkspaceID, identity.Subject, identity.Operation, identity.Key).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&saved).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		return saved, databaseError("锁定幂等回执", err)
	}
}

// Once 串行化同范围的写入；回调只做本地业务写入，不得等待外部服务。
func (r *ReceiptRepository) Once(ctx context.Context, workspaceID, subject, operation, key, digest string, work func(context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	identity := entity.Receipt{WorkspaceID: workspaceID, Subject: subject, Operation: operation, Key: key}
	var response json.RawMessage
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		saved, err := lockReceipt(tx, identity)
		if err != nil {
			return err
		}
		if time.Now().Before(saved.ExpiresAt) {
			response, err = replayResponse(saved, digest)
			return err
		}
		response, err = work(ctx)
		if err != nil {
			return err
		}
		update := entity.Receipt{Digest: digest, Response: response, ExpiresAt: time.Now().Add(receiptLifetime)}
		result := tx.Model(&entity.Receipt{}).Where(receiptKeyCondition, workspaceID, subject, operation, key).
			Select("digest", "response", "expires_at").Updates(update)
		if result.Error != nil {
			return databaseError("完成幂等回执", result.Error)
		}
		if result.RowsAffected != 1 {
			return domain.Problem("INTERNAL_ERROR", "", "无法完成幂等回执")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// PurgeExpired 在短事务中只读取过期回执的复合主键，跳过正在续用的键及其他网关已领取的行。
func (r *ReceiptRepository) PurgeExpired(ctx context.Context) (int64, error) {
	var removed int64
	err := r.database.Transaction(ctx, func(tx context.Context) error {
		db := r.database.Session(tx)
		now := time.Now().UTC()
		var keys []entity.Receipt
		err := db.Select("workspace_id", "subject", "operation", "key").
			Where("workspace_id = ? AND expires_at <= ?", domain.WorkspaceID, now).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Order("expires_at").Limit(500).Find(&keys).Error
		if err != nil {
			return databaseError("领取过期幂等回执", err)
		}
		if len(keys) == 0 {
			return nil
		}
		result := db.Where("workspace_id = ? AND expires_at <= ?", domain.WorkspaceID, now).Delete(&keys)
		if result.Error != nil {
			return databaseError("回收过期幂等回执", result.Error)
		}
		if result.RowsAffected != int64(len(keys)) {
			return domain.Problem("CONFLICT", "", "过期回执状态已变化")
		}
		removed = result.RowsAffected
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}
