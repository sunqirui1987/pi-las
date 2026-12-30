// Package domain 定义跨模块的安全错误和随机标识。
package domain

import (
	"crypto/rand"
	"encoding/hex"
)

// Error 只包含可以暴露给调用方的诊断，不得放入响应原文、地址或凭证。
type Error struct {
	StepKey   string `json:"step_key,omitempty"`
	Episode   *int64 `json:"first_episode,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Retryable bool   `json:"retryable"`
	NodeID    string `json:"node_id,omitempty"`
	RunID     string `json:"run_id,omitempty"`
	Affected  int    `json:"affected_episodes,omitempty"`
	Field     string `json:"field,omitempty"`
}

// Error 返回安全的诊断文本。
func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Problem 构造带字段定位的业务错误，默认不允许盲目重试。
func Problem(code, field, message string) *Error {
	return &Error{Code: code, Field: field, Message: message}
}

// ID 为持久化资源生成不可预测的随机标识。
func ID(prefix string) string {
	var b [16]byte
	rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}
