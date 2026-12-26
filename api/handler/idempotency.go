package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// Receipts 为 HTTP 写操作提供原子业务提交与结果重放。
type Receipts interface {
	// Replay 按范围、调用者、操作和键查找成功回执；过期或不存在时返回空，同键异参报冲突。
	Replay(ctx context.Context, project, subject, operation, key, digest string) (json.RawMessage, error)
	// Once 将业务写入与成功回执原子提交；同键重放不会再次调用 work，回调内禁止外部 I/O。
	Once(ctx context.Context, project, subject, operation, key, digest string, work func(context.Context) (json.RawMessage, error)) (json.RawMessage, error)
}

// writeOnce 先验证当下权限，再从规范化正文和资源 ID 计算摘要并提交写入。
func writeOnce[T any](w http.ResponseWriter, r *http.Request, receipts Receipts, action, operation, resourceID string, status int, request any, work func(context.Context) (T, error)) {
	writeOncePrepared(w, r, receipts, action, operation, resourceID, status, request, nil, work)
}

// writeOncePrepared 在外部校验前查询已有回执；回执事务仅用于本地业务写入。
func writeOncePrepared[T any](w http.ResponseWriter, r *http.Request, receipts Receipts, action, operation, resourceID string, status int, request any, prepare func(context.Context) error, work func(context.Context) (T, error)) {
	identity, err := authz.Require(r.Context(), action)
	if err != nil {
		Error(w, err)
		return
	}
	writeForIdentity(w, r, receipts, identity, operation, resourceID, status, request, prepare, work)
}

// WriteOnceFor 提交已由调用方授权的写入；平台管理使用显式选择并检查过的目标项目。
func WriteOnceFor[T any](w http.ResponseWriter, r *http.Request, receipts Receipts, identity auth.Identity, operation string, status int, request any, work func(context.Context) (T, error)) {
	writeForIdentity(w, r, receipts, identity, operation, "", status, request, nil, work)
}

// IdempotencyKey 校验写请求的幂等键；各业务自行确定持久化范围。
func IdempotencyKey(r *http.Request) (string, error) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || len(keys[0]) > 128 || strings.TrimSpace(keys[0]) == "" {
		return "", domain.Problem("INVALID_INPUT", "Idempotency-Key", "必须提供一个不超过 128 字节的幂等键")
	}
	return keys[0], nil
}

// writeForIdentity 复用幂等键校验和回执存储，不在此推断调用方权限。
func writeForIdentity[T any](w http.ResponseWriter, r *http.Request, receipts Receipts, identity auth.Identity, operation, resourceID string, status int, request any, prepare func(context.Context) error, work func(context.Context) (T, error)) {
	key, err := IdempotencyKey(r)
	if err != nil {
		Error(w, err)
		return
	}
	encoded, err := json.Marshal([]any{resourceID, request})
	if err != nil {
		Error(w, err)
		return
	}
	digest := sha256.Sum256(encoded)
	signature := hex.EncodeToString(digest[:])
	if prepare != nil {
		saved, err := receipts.Replay(r.Context(), identity.ProjectID, identity.Subject, operation, key, signature)
		if err != nil {
			Error(w, err)
			return
		}
		if saved != nil {
			writeJSON(w, status, saved)
			return
		}
		if err := prepare(r.Context()); err != nil {
			Error(w, err)
			return
		}
	}
	body, err := receipts.Once(r.Context(), identity.ProjectID, identity.Subject, operation, key, signature, func(ctx context.Context) (json.RawMessage, error) {
		result, err := work(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	})
	if err != nil {
		Error(w, err)
		return
	}
	writeJSON(w, status, body)
}
