// 本文件验证 ROS 接收失败只保留安全的校验详情，不持久化依赖错误原文。
package capture

import (
	"context"
	"errors"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// TestReceiverFailure 核对进程原因优先级、可见详情和网络故障脱敏。
func TestReceiverFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason string
		err    error
		code   string
		detail string
	}{
		{"接收中断", "INTERRUPTED", context.DeadlineExceeded, "INTERRUPTED", ""},
		{"处理超时", "REJECTED", context.DeadlineExceeded, "SEAL_TIMEOUT", ""},
		{"存储不可用", "REJECTED", domain.Problem("STORAGE_UNAVAILABLE", "file", "内部地址"), "STORAGE_UNAVAILABLE", ""},
		{"无授权目录", "REJECTED", domain.Problem("NO_ALLOWED_ROUTE", "file", "私有目录"), "NO_ALLOWED_ROUTE", ""},
		{"缺少分片", "REJECTED", domain.Problem("PARTS_MISSING", "streams", "设备补传提示"), "PARTS_MISSING", ""},
		{"容量限制", "REJECTED", domain.Problem("DATASET_LIMIT", "streams", "容量超限"), "DATASET_LIMIT", "容量超限"},
		{"未知异常", "REJECTED", errors.New("内部错误原文"), "REJECTED", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason := receiverFailure(tc.reason, tc.err)
			result := summary(entity.Capture{State: "FAILED", Failure: reason})
			if result.Failure != tc.code || result.FailureDetail != tc.detail {
				t.Fatal("接收故障的分类或脱敏错误")
			}
		})
	}
}
