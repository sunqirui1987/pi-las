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

// Once 串行化同范围的写入；回调只做本地业务写入，不得等待外部服务。
func (r *ReceiptRepository) Once(ctx context.Context, workspaceID, subject, operation, key, digest string, work func(context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	identity := entity.Receipt{WorkspaceID: workspaceID, Subject: subject, Operation: operation, Key: key}
	var response json.RawMessage
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		tx := r.database.Session(ctx)
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&identity).Error; err != nil {
			return databaseError("预约幂等键", err)
		}
		var saved entity.Receipt
		err := tx.Where(receiptKeyCondition, workspaceID, subject, operation, key).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&saved).Error
		if err != nil {
			return databaseError("锁定幂等回执", err)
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
