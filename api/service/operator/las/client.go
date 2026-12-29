// 本文件只访问固定的 LAS 北京地域接口，错误分类不读取上游自由文本。
package las

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

const endpoint = "https://operator.las.cn-beijing.volces.com/api/v1/"

// Client 只持有受控传输和工作台连接读取能力。
type Client struct {
	connections Connections
	http        *http.Client
	resolver    modelconnection.VideoResolver
}

// NewClient 由网关注入禁用重定向的公网客户端，测试显式提供替身。
func NewClient(connections Connections, client *http.Client, resolver modelconnection.VideoResolver) *Client {
	return &Client{connections: connections, http: client, resolver: resolver}
}

// request 的版本和算子由发布清单固定，任务号与数据互斥。
type request struct {
	OperatorID string          `json:"operator_id"`
	Version    string          `json:"operator_version"`
	Data       json.RawMessage `json:"data,omitempty"`
	TaskID     string          `json:"task_id,omitempty"`
}

// response 有意忽略上游错误原文及请求追踪编号。
type response struct {
	Metadata struct {
		ID         string `json:"task_id"`
		OperatorID string `json:"operator_id"`
		Version    string `json:"operator_version"`
		Code       string `json:"business_code"`
		Status     string `json:"task_status"`
	} `json:"metadata"`
	Data json.RawMessage `json:"data"`
}

// exchange 在构造完提交请求后才写派发标记，提交无明确响应时不猜测是否受理。
func (c *Client) exchange(ctx context.Context, key string, payload request, beforeDispatch func(context.Context) error) (response, error) {
	operation := "poll"
	level := slog.LevelDebug
	if payload.TaskID == "" {
		operation = "submit"
		level = slog.LevelInfo
		if beforeDispatch == nil {
			return response{}, lasDispatchDenied()
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return response{}, Invalid("无法构造火山数据湖请求")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+operation, bytes.NewReader(body))
	if err != nil {
		return response{}, lasDispatchDenied()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if beforeDispatch != nil {
		if err := beforeDispatch(ctx); err != nil {
			return response{}, err
		}
	}
	logger := logging.FromContext(ctx).With("component", "las", "operation", operation)
	started := time.Now()
	logger.Log(ctx, level, "operator.upstream_request_started", "method", http.MethodPost, "body_bytes", len(body))
	res, err := c.http.Do(req)
	if err != nil {
		if modelconnection.DeniedAddress(err) {
			return response{}, failure(operation, "non_public_address", 0, errors.Join(operator.ErrDispatchFinal, lasDispatchDenied()))
		}
		return response{}, uncertain(operation, logging.NetworkReason(err), 0)
	}
	defer res.Body.Close()
	status := res.StatusCode
	logger.Log(ctx, level, "operator.upstream_response", "upstream_status", status, "duration_ms", time.Since(started).Milliseconds())
	if status >= 500 || status == http.StatusRequestTimeout || (operation == "poll" && status == http.StatusTooManyRequests) {
		return response{}, uncertain(operation, "upstream_unavailable", status)
	}
	if status < 200 || status >= 300 {
		return response{}, rejection(operation, status, "", "")
	}
	const maxResponse = operator.MaxTaskData + (16 << 10)
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return response{}, uncertain(operation, logging.NetworkReason(err), status)
	}
	logger.Log(ctx, level, "operator.upstream_body_received", "body_bytes", len(raw), "duration_ms", time.Since(started).Milliseconds())
	var result response
	if len(raw) > maxResponse || json.Unmarshal(raw, &result) != nil {
		return response{}, failure(operation, "invalid_response", status, invalidOutput())
	}
	meta := result.Metadata
	if meta.Code == "" || (meta.OperatorID != "" && meta.OperatorID != payload.OperatorID) || (meta.Version != "" && meta.Version != payload.Version) {
		return response{}, failure(operation, "invalid_metadata", status, invalidOutput())
	}
	if meta.Code != "0" && !(operation == "poll" && meta.Status == "TIMEOUT") {
		return response{}, rejection(operation, status, meta.Code, meta.Status)
	}
	return result, nil
}

// lasDispatchDenied 在目标或派发授权不可用时拒绝出站。
func lasDispatchDenied() error {
	return domain.Problem("NO_ALLOWED_ROUTE", "las_connection", "无法使用火山数据湖派发路径")
}

// failure 仅使用固定操作、原因和状态，关联编号由队列提供。
func failure(operation, reason string, status int, cause error) error {
	return logging.Diagnose(cause, logging.Failure{Component: "las", Operation: operation, Reason: reason, UpstreamStatus: status})
}

// uncertain 未确认提交交给任务层保守结算，已保存编号的查询允许再次执行。
func uncertain(operation, reason string, status int) error {
	cause := errors.New("火山数据湖未返回明确结果")
	if operation == "poll" {
		cause = operator.ErrPollRetry
	}
	return failure(operation, reason, status, cause)
}

// rejection 将允许公开的机器码映射为固定诊断，错误正文可能含链接和样本。
func rejection(operation string, status int, code, state string) error {
	message := "火山数据湖处理失败，请检查媒体、访问授权和参数"
	reason := "upstream_failed"
	switch {
	case status == 401 || status == 403 || code == "ApiKey.Invalid" || code == "Authorization.Missing":
		message = "火山数据湖鉴权失败，请管理员检查 LAS API Key 和权限"
		reason = "authorization_rejected"
	case status == 429:
		message = "火山数据湖请求频率或并发超限"
		reason = "rate_limited"
	case code == "Model.InputLimitExceeded":
		message = "输入媒体超过火山数据湖限制，请检查尺寸、时长和帧数"
		reason = "input_limit"
	case status == 400 || code == "Parameter.Invalid" || code == "Parameter.Missing":
		message = "火山数据湖拒绝了输入，请检查参数和媒体格式"
		reason = "parameter_rejected"
	case state == "CANCELLED":
		message = "火山数据湖任务已取消"
		reason = "upstream_cancelled"
	case state == "EXPIRED":
		message = "火山数据湖任务已过期"
		reason = "upstream_expired"
	}
	return failure(operation, reason, status, errors.Join(operator.ErrDispatchFinal, domain.Problem("OPERATOR_FAILED", "", message)))
}
