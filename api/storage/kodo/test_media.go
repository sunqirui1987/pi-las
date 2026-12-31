// 本文件在录制空间中新增算子测试文件或公开录制，上传凭证和管理请求仅在服务端使用。
package kodo

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const testMediaTTL = time.Hour

// mediaEndpoint 仅在同一授权的 HTTPS S3 端点签发外发地址，不把后台请求发送到访问域名。
func (c Connection) mediaEndpoint() (s3Endpoint, error) {
	if c.S3Endpoint == "" {
		return s3Endpoint{}, domain.Problem("NO_ALLOWED_ROUTE", "s3_endpoint", "上传和外发视频需要配置 S3 区域端点")
	}
	return c.parseS3Endpoint()
}

// UploadTestMedia 仅向当前录制根的专用子目录上传，禁止重定向与自动补发。
func (c *Client) UploadTestMedia(ctx context.Context, workspace string, root storage.Location, media storage.TestMedia) (string, error) {
	grant, err := c.connection(ctx, workspace, root)
	if err != nil {
		return "", err
	}
	if grant.Purpose != storage.Recording || grant.WorkspaceID != workspace || grant.Location != root {
		return "", storage.NoReadRoute()
	}
	contentType := testMediaType(media.Format)
	key := root.Prefix + storage.TestMediaPrefix + domain.ID("") + "." + media.Format
	if contentType == "" || len(key) > 750 || !storage.ValidKey(key) {
		return "", domain.Problem("INVALID_INPUT", "file", "请检查文件类型和录制目录长度")
	}
	endpoint, err := grant.mediaEndpoint()
	if err != nil {
		return "", err
	}
	// 负载摘要必须覆盖同一次 PUT 的确切字节，拒绝截断输入。
	if media.Body == nil || media.Size <= 0 || media.Size > 256<<20 {
		return "", domain.Problem("INVALID_INPUT", "file", "测试文件大小无效")
	}
	data := make([]byte, media.Size)
	if _, err := io.ReadFull(media.Body, data); err != nil {
		return "", domain.Problem("INVALID_INPUT", "file", "测试文件不完整")
	}
	if err := c.putRecording(ctx, grant, key, contentType, data, "upload_test_media"); err != nil {
		return "", err
	}
	// 文件传输期间管理员可能停用或轮换连接，不能用旧授权签发新链接。
	current, err := c.connection(ctx, workspace, root)
	if err != nil {
		return "", err
	}
	if current != grant {
		return "", storage.NoReadRoute()
	}
	address, err := endpoint.presignGet(ctx, grant, key, testMediaTTL)
	if err != nil {
		return "", uploadFailure(grant, "upload_test_media", "sign_download", 0)
	}
	return address, nil
}

// testMediaType 只允许固定媒体类型，不信任浏览器提供的 MIME 或文件名。
func testMediaType(format string) string {
	switch format {
	case "mp4":
		return "video/mp4"
	case "mov":
		return "video/quicktime"
	case "webm":
		return "video/webm"
	case "csv":
		return "text/csv"
	case "mcap":
		return "application/octet-stream"
	default:
		return ""
	}
}

// putRecording 通过录制根的 S3 端点执行单次条件写入，禁止覆盖或对未知结果补发。
func (c *Client) putRecording(ctx context.Context, grant Connection, key, contentType string, data []byte, operation string) error {
	endpoint, err := grant.mediaEndpoint()
	if err != nil {
		return err
	}
	req, err := endpoint.payloadRequest(ctx, grant, key, http.MethodPut, data, contentType)
	if err != nil {
		return uploadFailure(grant, operation, "request_preparation_failed", 0)
	}
	client := *c.http
	client.Timeout = 10 * time.Minute
	response, err := client.Do(req)
	if err != nil {
		return uploadFailure(grant, operation, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return uploadFailure(grant, operation, "upload_rejected", response.StatusCode)
	}
	return nil
}

// uploadFailure 通过请求或命令结算关联连接和操作，只记录安全的阶段、原因和上游状态。
func uploadFailure(grant Connection, operation, reason string, status int) error {
	failure := storageFailure(grant, operation, "s3", reason, status)
	if reason == "canceled" {
		return logging.Diagnose(context.Canceled, failure)
	}
	return logging.Diagnose(domain.Problem("STORAGE_UNAVAILABLE", "file", "七牛上传未确认，请检查录制空间写入权限和网络后重试"), failure)
}
