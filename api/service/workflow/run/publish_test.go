// 本文件验证已完成算子后的只读检查边界，避免临时存储错误触发重复提交。
package run

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TestPublicationReadRetry 覆盖首次成功、短暂中断、持续不可用、修订冲突和撤权。
func TestPublicationReadRetry(t *testing.T) {
	for _, test := range []struct {
		code      string
		recovered bool
		calls     int
	}{
		{"", true, 1},
		{"STORAGE_UNAVAILABLE", true, 2},
		{"STORAGE_UNAVAILABLE", false, 2},
		{"INPUT_REVISION_CHANGED", false, 1},
		{"NO_ALLOWED_ROUTE", false, 1},
	} {
		var logs bytes.Buffer
		ctx := logging.WithLogger(t.Context(), logging.New(&logs).With("run_id", "run_fixture"))
		calls := 0
		bindings := []dataset.InputRevision{{ID: "source-private"}}
		err := verifyPublication(ctx, bindings, func(_ context.Context, refs []dataset.InputRevision) error {
			calls++
			if len(refs) != 1 || refs[0].ID != bindings[0].ID {
				t.Fatal("执行时切换了录制")
			}
			if test.code == "" || calls > 1 && test.recovered {
				return nil
			}
			return domain.Problem(test.code, "location", "读取失败")
		})
		if calls != test.calls || (err == nil) != test.recovered {
			t.Fatal(test.code, calls, err)
		}
		if strings.Count(logs.String(), "workflow.publication_read_retry") != test.calls-1 || strings.Contains(logs.String(), "source-private") {
			t.Fatal("重读日志次数错误或包含私有输入")
		}
		if test.calls == 2 && !strings.Contains(logs.String(), "run_fixture") {
			t.Fatal("缺少关联运行编号")
		}
	}
}
