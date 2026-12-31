// 本文件使用隔离 PostgreSQL 验证回执过期与同键受理的事务顺序。
package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestReceiptCleanup 验证单批上限、跳过在用键、作用域隔离以及续用后的重放。
func TestReceiptCleanup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	db := newMemberTestDatabase(t).WithContext(ctx)
	repo := store.NewReceiptRepository(store.NewDatabase(db))
	old := entity.Receipt{
		WorkspaceID: domain.WorkspaceID,
		Subject:     "alpha",
		Operation:   "test",
		Key:         "active",
		ExpiresAt:   time.Now().Add(-time.Hour),
	}
	other := old
	other.WorkspaceID = "other"
	live := old
	live.Key = "live"
	live.ExpiresAt = time.Now().Add(time.Hour)
	rows := []entity.Receipt{old, other, live}
	for i := range 501 {
		row := old
		row.Key = fmt.Sprintf("expired-%d", i)
		rows = append(rows, row)
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	// 在续用事务持锁期间，从独立连接回收过期行，不应阻塞或删除同键。
	calls := 0
	work := func(context.Context) (json.RawMessage, error) {
		calls++
		for _, want := range []int64{500, 1, 0} {
			n, err := repo.PurgeExpired(ctx)
			if err != nil || n != want {
				return nil, fmt.Errorf("清理数量 %d，预期 %d，错误 %v", n, want, err)
			}
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
	for range 2 {
		reply, err := repo.Once(ctx, old.WorkspaceID, old.Subject, old.Operation, old.Key, "new", work)
		if err != nil || string(reply) != `{"ok":true}` || calls != 1 {
			t.Fatal("清理期间续用或重放失败", err)
		}
	}
	for _, row := range []entity.Receipt{other, live, old} {
		var saved entity.Receipt
		if err := db.Where("workspace_id = ? AND subject = ? AND operation = ? AND key = ?", row.WorkspaceID, row.Subject, row.Operation, row.Key).Take(&saved).Error; err != nil {
			t.Fatal("误删回执", err)
		}
	}
}
