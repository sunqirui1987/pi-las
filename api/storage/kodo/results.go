// 本文件将不可变的结果对象写入七牛 S3，并逐个回读校验，重入只接受相同内容。
package kodo

import (
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ResultGrants 只为当前成员重新授权管理员设置的结果根。
type ResultGrants interface {
	// ResultLocations 列出当前启用的目标。
	ResultLocations(context.Context, string) ([]storage.Location, error)
	// ResultConnection 重新校验精确根和凭证。
	ResultConnection(context.Context, string, storage.Location) (Connection, error)
}

// ResultWriter 禁止代理和重定向，不复用输入下载权限。
type ResultWriter struct {
	grants ResultGrants
	client *http.Client
}

// NewResultWriter 只构造连接，不接触外部服务。
func NewResultWriter(grants ResultGrants) *ResultWriter {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &ResultWriter{grants: grants, client: &http.Client{Transport: transport, CheckRedirect: denyRedirect, Timeout: 2 * time.Minute}}
}

// Targets 仅列出具备结果用途的连接。
func (w *ResultWriter) Targets(ctx context.Context, workspace string) ([]storage.Location, error) {
	return w.grants.ResultLocations(ctx, workspace)
}

// CheckResultRoot 在预检和登记时仅校验连接、端点与授权，不发出网络请求。
func (w *ResultWriter) CheckResultRoot(ctx context.Context, workspace string, root storage.Location) error {
	_, _, err := w.authorize(ctx, workspace, root, storage.WorkflowPrefix+"manifest.json", nil)
	return err
}

// WriteResult 每次写入前对比现有内容。连接中断时由下一次导出核实远端，不在错误分支盲目补写。
func (w *ResultWriter) WriteResult(ctx context.Context, workspace string, root storage.Location, relative string, body []byte) (bool, error) {
	grant, endpoint, err := w.authorize(ctx, workspace, root, relative, body)
	if err != nil {
		return false, err
	}
	key := root.Prefix + relative
	found, err := w.verify(ctx, grant, endpoint, key, body)
	if err != nil || found {
		return found, err
	}
	req, err := endpoint.payloadRequest(ctx, grant, key, http.MethodPut, body, "application/octet-stream")
	if err != nil {
		return false, writeFailure(grant, "sign", 0)
	}
	response, err := w.client.Do(req)
	if err != nil {
		return false, writeFailure(grant, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusPreconditionFailed && (response.StatusCode < 200 || response.StatusCode >= 300) {
		return false, writeFailure(grant, "put_rejected", response.StatusCode)
	}
	found, err = w.verify(ctx, grant, endpoint, key, body)
	if err != nil {
		return false, err
	}
	if !found {
		return false, writeFailure(grant, "missing_after_put", 404)
	}
	return response.StatusCode == http.StatusPreconditionFailed, nil
}

// verify 不依赖服务商的分块 ETag 算法，按长度和完整内容校验。
func (w *ResultWriter) verify(ctx context.Context, grant Connection, endpoint s3Endpoint, key string, body []byte) (bool, error) {
	req, err := endpoint.request(ctx, grant, key, http.MethodGet)
	if err != nil {
		return false, writeFailure(grant, "sign", 0)
	}
	response, err := w.client.Do(req)
	if err != nil {
		return false, writeFailure(grant, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if response.StatusCode != http.StatusOK {
		return false, writeFailure(grant, "verify_rejected", response.StatusCode)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(response.Body, int64(len(body))+1))
	if err != nil {
		return false, writeFailure(grant, logging.NetworkReason(err), response.StatusCode)
	}
	if size != int64(len(body)) || [32]byte(hash.Sum(nil)) != sha256.Sum256(body) {
		return false, logging.Diagnose(domain.Problem("CONFLICT", "location", "结果文件已存在且内容不同，未覆盖"), storageFailure(grant, "verify_result", "s3", "digest_mismatch", response.StatusCode))
	}
	return true, nil
}

// writeFailure 只保留可供排查的安全分类，禁止输出签名请求和响应正文。
func writeFailure(grant Connection, reason string, status int) error {
	return logging.Diagnose(domain.Problem("STORAGE_UNAVAILABLE", "connection_id", "七牛结果写入或校验失败，请重试以继续核验"), storageFailure(grant, "write_result", "s3", reason, status))
}

// authorize 每次读写均检查完整根，录制上下文只允许访问本次采集专属前缀。
func (w *ResultWriter) authorize(ctx context.Context, workspace string, root storage.Location, relative string, writing []byte) (Connection, s3Endpoint, error) {
	if root.Artifact != "" || !root.Valid() || !storage.ValidKey(relative) || len(root.Prefix+relative) > 1024 {
		return Connection{}, s3Endpoint{}, domain.Problem("INVALID_INPUT", "location", "结果路径无效")
	}
	grant, err := w.grants.ResultConnection(ctx, workspace, root)
	if err != nil {
		return Connection{}, s3Endpoint{}, err
	}
	// 设备可封存自己提交的精确字节，不能按猜测的摘要读取共享媒体或写入任意共享键。
	allowed := strings.HasPrefix(relative, grant.AllowedPrefix)
	if len(writing) > 0 && strings.HasPrefix(relative, storage.RawPrefix) {
		allowed = relative == storage.VideoKey(workspace, writing)
	}
	if grant.Purpose != storage.Result || grant.Location != root || grant.WorkspaceID != workspace || !allowed {
		return Connection{}, s3Endpoint{}, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "结果存储范围已变化")
	}
	endpoint, err := grant.parseS3Endpoint()
	if err != nil {
		return Connection{}, s3Endpoint{}, err
	}

	return grant, endpoint, nil
}

// ReadResult 只读取已登记的有界对象，调用方继续校验内容摘要。
func (w *ResultWriter) ReadResult(ctx context.Context, workspace string, root storage.Location, relative string, size int64) ([]byte, error) {
	grant, endpoint, err := w.authorize(ctx, workspace, root, relative, nil)
	if err != nil {
		return nil, err
	}
	if size <= 0 || size > 256<<20 {
		return nil, domain.Problem("DATASET_LIMIT", "file", "对象长度超限")
	}
	req, err := endpoint.request(ctx, grant, root.Prefix+relative, http.MethodGet)
	if err != nil {
		return nil, readResultFailure(grant, "sign", 0)
	}
	response, err := w.client.Do(req)
	if err != nil {
		return nil, readResultFailure(grant, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, readResultFailure(grant, "get_rejected", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, size+1))
	if err != nil {
		return nil, readResultFailure(grant, logging.NetworkReason(err), response.StatusCode)
	}
	return body, nil
}

// readResultFailure 保留读取阶段和上游状态，禁止输出私有路径或响应。
func readResultFailure(grant Connection, reason string, status int) error {
	return logging.Diagnose(domain.Problem("STORAGE_UNAVAILABLE", "connection_id", "读取七牛托管文件失败"), storageFailure(grant, "read_result", "s3", reason, status))
}
