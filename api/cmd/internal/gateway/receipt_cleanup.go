// 本文件管理幂等回执回收循环的节奏和关停，查询及事务由仓储负责。
package gateway

import (
	"context"
	"log/slog"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/store"
)

// receiptCleanup 与 HTTP 共享连接池，网关退出时取消未结束的清理事务。
type receiptCleanup struct {
	receipts *store.ReceiptRepository
}

// Serve 积压时分批让出连接，空闲或失败时退避，不记录调用方和幂等键。
func (worker receiptCleanup) Serve(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	logger := logging.FromContext(ctx).With("workspace_id", domain.WorkspaceID)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		count, err := worker.receipts.PurgeExpired(ctx)
		if ctx.Err() != nil {
			return
		}
		delay := time.Minute
		if err != nil {
			logger.LogAttrs(ctx, slog.LevelError, "receipt.cleanup_failed", logging.ErrorAttrs(err)...)
		} else if count > 0 {
			logger.InfoContext(ctx, "receipt.cleaned", "count", count)
			delay = time.Second
		}
		timer.Reset(delay)
	}
}
