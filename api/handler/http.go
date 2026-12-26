// Package handler 处理 HTTP 请求与响应，不直接访问数据库。
package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// maxBodyBytes 限制工作流写请求体为 1 MiB。
const maxBodyBytes = 1 << 20

// readJSON 只接收有大小限制的单个 JSON 对象。
func readJSON(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, domain.Problem("INVALID_INPUT", "Content-Type", "请求必须使用 application/json")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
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
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	body, err := readJSON(w, r)
	if err != nil {
		return err
	}
	return decode(body, target)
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
	if _, err := w.Write(body); err != nil {
		slog.Debug("HTTP 响应未完整送达", "status", status)
	}
}

// Error 映射安全错误；已取消的请求不再尝试发送错误响应。
func Error(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	var problem *domain.Error
	if !errors.As(err, &problem) {
		problem = domain.Problem("INTERNAL_ERROR", "", "服务未能完成请求")
	}
	result := *problem
	result.RequestID = domain.ID("req_")
	status := errorStatus(result.Code)
	if status >= http.StatusInternalServerError {
		// 下层错误可能含外部原文，仅记录安全分类与排查编号。
		slog.Error("请求处理失败", "request_id", result.RequestID, "code", result.Code)
	}
	Respond(w, status, result)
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
	case "CONFLICT", "INPUT_REVISION_CHANGED", "AGENT_CREATION_UNKNOWN":
		return http.StatusConflict
	case "LOGIN_BUSY", "ASSISTANT_BUSY":
		return http.StatusTooManyRequests
	case "INVALID_GRAPH", "INVALID_PARAMETER", "DATASET_LIMIT", "UNSUPPORTED_FORMAT", "NO_READABLE_SAMPLE":
		return http.StatusUnprocessableEntity
	case "ASSISTANT_UNAVAILABLE":
		return http.StatusServiceUnavailable
	case "STORAGE_UNAVAILABLE", "OPERATOR_UNREACHABLE", "MANAGED_AGENTS_UNAVAILABLE":
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}
