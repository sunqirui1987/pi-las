// 本文件定义管理员独立测试的诊断投影及框架阶段。
package execution

import (
	"context"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TestEventCode 是执行服务和前端共用的稳定阶段标识。
type TestEventCode string

const (
	EventAccepted        TestEventCode = "accepted"
	EventClaimed         TestEventCode = "claimed"
	EventReclaimed       TestEventCode = "reclaimed"
	EventReadingInput    TestEventCode = "reading_input"
	EventCheckingAccess  TestEventCode = "checking_access"
	EventExecuting       TestEventCode = "executing"
	EventSavingOutput    TestEventCode = "saving_output"
	EventVerifyingOutput TestEventCode = "verifying_output"
	EventCompletingTest  TestEventCode = "completing_test"
	EventModelDispatch   TestEventCode = "model_dispatch"
	EventSucceeded       TestEventCode = "succeeded"
	EventFailed          TestEventCode = "failed"
)

// TestEvent 不包含输入样本、请求正文和私有位置；顺序由同一运行分配。
type TestEvent struct {
	Sequence   int           `json:"sequence"`
	Code       TestEventCode `json:"code"`
	At         time.Time     `json:"at"`
	Episode    *int64        `json:"episode_index,omitempty"`
	HTTPStatus int           `json:"http_status,omitempty"`
}

// AcceptedTestEvent 用运行的原始受理时间生成首条诊断。
func AcceptedTestEvent(run entity.ExecutionRun) TestEvent {
	return TestEvent{Sequence: 1, Code: EventAccepted, At: run.CreatedAt}
}

// testPhase 先记录即将进入的阶段，失败时保留最后进入的位置。
func (s *Service) testPhase(ctx context.Context, run entity.ExecutionRun, code TestEventCode) error {
	if run.Kind != TestKind {
		return nil
	}
	return s.repository.AppendTestEvent(ctx, run, TestEvent{Code: code})
}

// testDiagnostic 只接受依赖允许的已知事件及有界数字，不持久化自由文本。
func (s *Service) testDiagnostic(run entity.ExecutionRun, dependency operator.Dependency) func(context.Context, operator.Diagnostic) error {
	return func(ctx context.Context, event operator.Diagnostic) error {
		valid := false
		if dependency == operator.ModelConnection && event.Episode >= 0 {
			switch event.Code {
			case operator.DiagnosticClipPreparing, operator.DiagnosticAnnotationValidated:
				valid = event.HTTPStatus == 0
			case operator.DiagnosticModelResponse:
				valid = event.HTTPStatus >= 100 && event.HTTPStatus <= 599
			}
		}
		if !valid {
			return domain.Problem("INTERNAL_ERROR", "", "算子测试诊断无效")
		}
		return s.repository.AppendTestEvent(ctx, run, TestEvent{
			Code: TestEventCode(event.Code), Episode: &event.Episode, HTTPStatus: event.HTTPStatus,
		})
	}
}
