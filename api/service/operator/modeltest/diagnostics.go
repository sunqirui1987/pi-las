// 本文件将测试终态映射为固定公开诊断，防止上游原文进入回执。
package modeltest

import (
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
)

const (
	unknownResult  = "MODEL_RESULT_UNKNOWN"
	invalidResult  = "INVALID_MODEL_RESULT"
	incompleteTurn = "MODEL_TURN_INCOMPLETE"
	unavailable    = "MANAGED_AGENTS_UNAVAILABLE"
	writeFailure   = "TEST_OUTPUT_UNAVAILABLE"
)

// validLabel 白名单避免将模型的任意文本或私有配置落库、返回。
func validLabel(label string) bool {
	return label == "success" || label == "failure" || label == "unknown"
}

// TerminalResultProblem 为独立测试和正式运行投影相同的安全终态诊断。
func TerminalResultProblem(err error) *domain.Error {
	var problem *domain.Error
	if errors.As(err, &problem) {
		switch problem.Code {
		case incompleteTurn, "MODEL_TOOL_NOT_ALLOWED", "MODEL_BUDGET_REACHED", "MODEL_REFUSED",
			"MODEL_BUSY", "MODEL_REQUEST_FAILED", "MODEL_BILLING_ERROR":
			return testFailure(problem.Code)
		}
	}
	return testFailure(invalidResult)
}

// failureCode 只允许可公开的存储与输入诊断，其余异常统一映射到业务阶段。
func failureCode(err error, fallback string) string {
	var problem *domain.Error
	if errors.As(err, &problem) {
		switch problem.Code {
		case "INPUT_REVISION_CHANGED", "NO_ALLOWED_ROUTE", "NOT_FOUND", "FORBIDDEN", "DATASET_LIMIT":
			return problem.Code
		case "INVALID_INPUT":
			return "TEST_CAMERA_INVALID"
		}
	}
	return fallback
}

// testFailure 把终态映射为固定诊断，不复制外部错误原文。
func testFailure(code string) *domain.Error {
	switch code {
	case unknownResult:
		return domain.Problem(code, "", "无法确认七牛测试结果，系统没有重新发送")
	case invalidResult:
		return domain.Problem(code, "", "模型输出无效：请确保提示词只描述判定标准，输出须为包含唯一 label 字段的 JSON，取值为 success、failure 或 unknown")
	case incompleteTurn:
		return domain.Problem(code, "", "七牛会话未正常完成，未返回明确的失败原因。请在七牛控制台核对本次调用")
	case "MODEL_TOOL_NOT_ALLOWED":
		return domain.Problem(code, "", "模型尝试调用工具。请使用只描述画面判定标准的任务提示词，不要求模型调用工具")
	case "MODEL_BUDGET_REACHED":
		return domain.Problem(code, "", "七牛会话达到预算限制，请检查 AI 智能体的配额设置")
	case "MODEL_REFUSED":
		return domain.Problem(code, "", "模型拒绝处理本轮输入，请核对任务提示词和所选录制")
	case "MODEL_BUSY":
		return domain.Problem(code, "", "模型服务过载或达到调用频率限制，请稍后重新发起")
	case "MODEL_REQUEST_FAILED":
		return domain.Problem(code, "", "七牛未能完成模型请求。请检查当前版本绑定的模型是否支持 JPEG 图像输入，并在七牛控制台核对调用")
	case "MODEL_BILLING_ERROR":
		return domain.Problem(code, "", "七牛返回计费异常，请检查平台账号的计费状态")
	case "INPUT_REVISION_CHANGED":
		return domain.Problem(code, "input_revision", "数据集已变化，请重新选择 Episode 并确认")
	case "NOT_FOUND", "NO_ALLOWED_ROUTE":
		return domain.Problem(code, "dataset_id", "数据集或结果区不存在，或授权已撤销")
	case "TEST_CAMERA_INVALID":
		return domain.Problem(code, "camera_key", "所选 Episode 没有此相机")
	case "TEST_EVIDENCE_UNAVAILABLE":
		return domain.Problem(code, "camera_key", "无法提取相机画面，请检查录制及服务端视频处理配置")
	case "DATASET_LIMIT":
		return domain.Problem(code, "dataset_id", "源分片或隔离结果超过测试大小限制")
	case writeFailure:
		return domain.Problem(code, "target_connection_id", "未能生成、写入或验证隔离的 LeRobot V3 数据集")
	case "FORBIDDEN":
		return domain.Problem(code, "", "发起测试的身份已无权继续执行")
	default:
		return domain.Problem(unavailable, "", "算子绑定或AI智能体平台连接不可用")
	}
}
