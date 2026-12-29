// 本文件验证后台视频裁剪与交互预览共用解码名额，等待不会造成重复派发。
package dataset

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// busyVideoService 占满全部名额，模拟已有两条工作流同时裁剪。
func busyVideoService(t *testing.T) *DatasetService {
	t.Helper()
	service := NewDatasetService(nil, nil)
	for range parallelPreviewVideos {
		if err := service.acquireVideoSlot(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	return service
}

// TestVideoSlotContention 后台请求等到释放才继续，控制台预览立即报告繁忙。
func TestVideoSlotContention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := busyVideoService(t)
		var problem *domain.Error
		err := service.acquireVideoSlot(t.Context(), false)
		if !errors.As(err, &problem) || problem.Code != "VIDEO_BUSY" {
			t.Fatal("预览应立即返回忙碌状态")
		}
		var logs bytes.Buffer
		ctx := logging.WithLogger(t.Context(), logging.New(&logs).With("task_id", "task_fixture"))
		result := make(chan error, 1)
		go func() {
			result <- service.acquireVideoSlot(ctx, true)
		}()
		synctest.Wait()
		if len(result) != 0 || !strings.Contains(logs.String(), "workflow.clip_waiting") || !strings.Contains(logs.String(), "task_fixture") {
			t.Fatal("后台应等待名额并关联原任务")
		}
		<-service.videoSlots
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if len(service.videoSlots) != parallelPreviewVideos {
			t.Fatal("后台没有占用刚释放的名额")
		}
	})
}

// TestVideoSlotDeadline 等待中取消或超时均归还控制权，不影响其他任务持有的名额。
func TestVideoSlotDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := busyVideoService(t)
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			result <- service.acquireVideoSlot(ctx, true)
		}()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatal("取消应终止等待")
		}
		deadline, stop := context.WithTimeout(t.Context(), readTimeout)
		defer stop()
		start := time.Now()
		if err := service.acquireVideoSlot(deadline, true); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("等待不应超出读取预算")
		}
		if time.Since(start) != readTimeout || len(service.videoSlots) != parallelPreviewVideos {
			t.Fatal("等待改变了预算或其他任务持有的名额")
		}
	})
}
