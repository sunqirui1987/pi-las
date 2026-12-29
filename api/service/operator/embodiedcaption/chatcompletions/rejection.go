// 本文件将明确的模型拒绝转换为固定文案，隔离第三方错误正文。
package chatcompletions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// responseRejection 保留明确失败的结算语义，只发布允许的诊断分类。
func responseRejection(response *http.Response) error {
	status := response.StatusCode
	reason := "upstream_rejected"
	message := fmt.Sprintf("模型服务拒绝请求（HTTP %d）。%s", status, rejectionHint(status))
	if status == http.StatusUnauthorized && modelKeyDisabled(response.Body) {
		reason = "upstream_api_key_disabled"
		message = "模型服务已禁用当前 API Key（HTTP 401）。请在服务商后台签发新 Key，更新「大模型配置」后重新运行。"
	}
	problem := domain.Problem("OPERATOR_FAILED", "", message)
	return modelFailure(errors.Join(operator.ErrDispatchFinal, problem), reason, status)
}

// modelKeyDisabled 只识别已确认的机器码；未知、超限或读取失败时沿用 HTTP 401 的提示。
func modelKeyDisabled(body io.Reader) bool {
	const maxErrorBytes = 8 << 10
	data, err := io.ReadAll(io.LimitReader(body, maxErrorBytes+1))
	if err != nil || len(data) > maxErrorBytes {
		return false
	}
	var result struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return false
	}
	return result.Error.Code == "auth_api_key_disabled"
}

// rejectionHint 按 HTTP 状态区分认证、授权、协议和配额问题。
func rejectionHint(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "模型服务未接受当前 API Key。请核对「大模型配置」中的 Key 是否由该服务签发且仍有效。"
	case http.StatusForbidden:
		return "请确认当前模型 API Key 有权调用所填模型。"
	case http.StatusNotFound:
		return "请核对大模型配置的 Base URL 和 model_name，并确认模型服务提供 Chat Completions 接口。"
	case http.StatusTooManyRequests:
		return "模型服务达到调用限制，请检查配额或稍后再试。"
	case http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return "请换成服务支持的短视频格式和大小，确认视频直链可由模型读取。"
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "请确认所选模型支持视频输入，并核对视频链接、编码格式和采样参数。"
	default:
		return "请联系管理员按任务 ID 检查模型连接和上游状态。"
	}
}
