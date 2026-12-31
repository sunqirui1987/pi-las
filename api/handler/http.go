// Package handler 处理 HTTP 请求与响应，不直接访问数据库。
package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// RequestIDHeader 是网关生成的排查编号响应头，不采用客户端传入值。
const RequestIDHeader = "X-Request-ID"

// maxBodyBytes 限制普通 JSON 表单为 1 MiB，文件导入单独限长。
const maxBodyBytes = 1 << 20

// readJSON 只接收有大小限制的单个 JSON 对象。
func readJSON(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return readJSONLimit(w, r, maxBodyBytes)
}

// readJSONLimit 对请求体只施加一次当前接口的字节限制。
func readJSONLimit(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, domain.Problem("INVALID_INPUT", "Content-Type", "请求必须使用 application/json")
	}
	body, err := io.ReadAll(limitBody(w, r.Body, limit))
	if err != nil {
		return nil, domain.Problem("INVALID_INPUT", "body", "无法读取请求体或请求体过大")
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' || !json.Valid(body) {
		return nil, domain.Problem("INVALID_INPUT", "body", "请求体必须是一个 JSON 对象")
	}
	return body, nil
}

// ReadForm 读取严格的管理表单并限制单次提交大小。
func ReadForm(w http.ResponseWriter, r *http.Request, target any) error {
	return ReadFormLimit(w, r, target, 16<<10)
}

// ReadFormLimit 用指定字节上限解码严格的 JSON 表单。
func ReadFormLimit(w http.ResponseWriter, r *http.Request, target any, limit int64) error {
	body, err := readJSONLimit(w, r, min(limit, maxBodyBytes))
	if err != nil {
		return err
	}
	return decode(body, target)
}

// limitBody 让 net/http 在超限时仍能通知底层连接，日志包装不改变连接处理。
func limitBody(w http.ResponseWriter, body io.ReadCloser, limit int64) io.ReadCloser {
	for {
		wrapper, ok := w.(interface {
			// Unwrap 返回真正管理 HTTP 连接的响应写入器。
			Unwrap() http.ResponseWriter
		})
		if !ok {
			return http.MaxBytesReader(w, body, limit)
		}
		w = wrapper.Unwrap()
	}
}

// decode 严格映射类型，使用 json.Number 避免参数数字在解码时丢失精度。
func decode(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return domain.Problem("INVALID_INPUT", "body", "请求包含未知字段或字段类型不正确")
	}
	return nil
}

// Respond 序列化成功响应，在写入状态码之前处理编码失败。
func Respond(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		Error(w, err)
		return
	}
	writeJSON(w, status, body)
}

// writeJSON 输出已编码的 JSON；客户端断开后不再尝试发送另外的响应。
func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// 路由层记录写入结果；已经开始发送的响应不尝试补发。
	_, _ = w.Write(body)
}

// Error 映射安全错误；已取消的请求不再尝试发送错误响应。
func Error(w http.ResponseWriter, err error) {
	if recorder, ok := w.(interface {
		// RecordError 将安全诊断延迟到路由结算时，避免重复记录。
		RecordError(error)
	}); ok {
		recorder.RecordError(err)
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	var problem *domain.Error
	if !errors.As(err, &problem) {
		problem = domain.Problem("INTERNAL_ERROR", "", "服务未能完成请求")
	}
	result := *problem
	result.RequestID = w.Header().Get(RequestIDHeader)
	if result.RequestID == "" {
		result.RequestID = domain.ID("req_")
		w.Header().Set(RequestIDHeader, result.RequestID)
	}
	Respond(w, errorStatus(result.Code), result)
}

// RecordActor 允许已认证的处理器附加操作人；不向业务层传入响应记录器。
func RecordActor(w http.ResponseWriter, identity auth.Identity) {
	if recorder, ok := w.(interface {
		// RecordActor 保存服务端确认的身份，不包含登录凭证。
		RecordActor(auth.Identity)
	}); ok {
		recorder.RecordActor(identity)
	}
}

// errorStatus 将领域错误分类映射到 HTTP 状态码。
func errorStatus(code string) int {
	switch code {
	case "INVALID_INPUT":
		return http.StatusBadRequest
	case "UNAUTHENTICATED":
		return http.StatusUnauthorized
	case "FORBIDDEN", "NO_ALLOWED_ROUTE":
		return http.StatusForbidden
	case "NOT_FOUND":
		return http.StatusNotFound
	case "PARTS_MISSING", "CONFLICT", "INPUT_REVISION_CHANGED", "WORKFLOW_ACTIVE", "UPSTREAM_CACHE_MISSING":
		return http.StatusConflict
	case "LOGIN_BUSY", "VIDEO_BUSY":
		return http.StatusTooManyRequests
	case "INVALID_SAMPLE", "INVALID_GRAPH", "INVALID_PARAMETER", "DATASET_LIMIT", "NO_READABLE_SAMPLE", "VIDEO_INVALID", "VIDEO_TOO_LONG", "VIDEO_TOO_LARGE":
		return http.StatusUnprocessableEntity
	case "VIDEO_UNAVAILABLE":
		return http.StatusServiceUnavailable
	case "STORAGE_UNAVAILABLE", "OPERATOR_UNREACHABLE":
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

// readStatus 区分缺少状态与显式启用。
func readStatus(w http.ResponseWriter, r *http.Request) (bool, bool) {
	var input struct {
		Disabled *bool `json:"disabled"`
	}
	if err := ReadForm(w, r, &input); err != nil {
		Error(w, err)
		return false, false
	}
	if input.Disabled == nil {
		Error(w, domain.Problem("INVALID_INPUT", "disabled", "请指定启用或停用状态"))
		return false, false
	}
	return *input.Disabled, true
}

// respondResult 在成功时写入投影或空响应，失败时统一映射领域错误。
func respondResult(w http.ResponseWriter, status int, result any, err error) {
	if err != nil {
		Error(w, err)
		return
	}
	if status == http.StatusNoContent {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		return
	}
	Respond(w, status, result)
}
