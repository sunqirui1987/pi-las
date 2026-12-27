// 本文件限制算子可上报的诊断，禁止传入任意日志正文。
package operator

import "context"

// DiagnosticCode 区分算子执行内部的可见阶段。
type DiagnosticCode string

const (
	DiagnosticClipPreparing       DiagnosticCode = "clip_preparing"
	DiagnosticModelResponse       DiagnosticCode = "model_response"
	DiagnosticAnnotationValidated DiagnosticCode = "annotation_validated"
)

// Diagnostic 携带原始 Episode 索引和可选的数字 HTTP 状态，不含模型响应或样本。
type Diagnostic struct {
	Code       DiagnosticCode
	Episode    int64
	HTTPStatus int
}

// Report 在测试时同步记录进度；无记录能力的正式运行无需写日志。
func (call Call) Report(ctx context.Context, event Diagnostic) error {
	if call.RecordDiagnostic == nil {
		return nil
	}
	return call.RecordDiagnostic(ctx, event)
}
