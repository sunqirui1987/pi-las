// 本文件读取限长响应并区分收到响应头、读完正文和可用的标注回复。
package chatcompletions

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/logging"
)

// maxResponseBytes 限制读取的上游 JSON；额外读取一个字节用于识别超限。
const maxResponseBytes = 768 << 10

// readModelResponse 只将完整、正常结束的文本回复交给算子校验。
func readModelResponse(ctx context.Context, response *http.Response, started time.Time) (modelResponse, error) {
	status := response.StatusCode
	logger := logging.FromContext(ctx)
	logger.InfoContext(ctx, "operator.upstream_response", "operation", "infer", "upstream_status", status,
		"duration_ms", time.Since(started).Milliseconds())
	if status >= 500 || status == http.StatusRequestTimeout || status == http.StatusAccepted {
		message := fmt.Sprintf("模型服务返回 HTTP %d，未提供可确认的标注结果。未自动重新发起。", status)
		return modelResponse{}, unconfirmedResponse(nil, "upstream_status", status, message)
	}
	if status != http.StatusOK {
		return modelResponse{}, responseRejection(response)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		reason := "response_body_interrupted"
		message := "已收到模型服务响应头，但读取结果时连接中断，未获得完整标注。未自动重新发起。"
		if logging.NetworkReason(err) == "timeout" {
			reason = "response_body_timeout"
			message = "已收到模型服务响应头，但读取结果超时，未获得完整标注。未自动重新发起。"
		}
		return modelResponse{}, unconfirmedResponse(err, reason, status, message)
	}
	if len(body) > maxResponseBytes {
		return modelResponse{}, responseFailure("response_too_large", status, "模型回复超过可处理的大小，请缩短视频区间或减少标注范围。")
	}
	logger.InfoContext(ctx, "operator.upstream_body_received", "operation", "infer", "upstream_status", status,
		"response_bytes", len(body), "duration_ms", time.Since(started).Milliseconds())
	return decodeModelResponse(body, status)
}

// decodeModelResponse 区分格式、截断和空回复，只使用固定文案和原因。
func decodeModelResponse(body []byte, status int) (modelResponse, error) {
	var result modelResponse
	if json.Unmarshal(body, &result) != nil || len(result.Choices) != 1 {
		return modelResponse{}, responseFailure("invalid_model_response", status, "模型已回复，但响应格式不符合接口要求。请检查所选模型和接口配置。")
	}
	choice := result.Choices[0]
	if choice.FinishReason == "length" {
		return modelResponse{}, responseFailure("model_output_truncated", status, "模型回复达到输出上限，标注不完整。请缩短视频区间或减少标注范围。")
	}
	if choice.FinishReason != "stop" || strings.TrimSpace(choice.Message.Content) == "" {
		return modelResponse{}, responseFailure("missing_model_output", status, "模型已回复，但没有返回完整的标注文本。请检查所选模型是否支持视频输入。")
	}
	return result, nil
}
