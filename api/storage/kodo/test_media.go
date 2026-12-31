// 本文件在录制空间中新增算子测试文件或公开录制，上传凭证和管理请求仅在服务端使用。
package kodo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const testMediaTTL = time.Hour

// testMediaPolicy 限定精确的单个对象、文件长度和新增语义。
type testMediaPolicy struct {
	Scope      string `json:"scope"`
	Deadline   int64  `json:"deadline"`
	InsertOnly int    `json:"insertOnly"`
	MinSize    int64  `json:"fsizeMin"`
	MaxSize    int64  `json:"fsizeLimit"`
}

// UploadTestMedia 仅向当前录制根的专用子目录上传。区域发现和上传都禁止重定向与自动补发。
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
	// 先确保可按配置生成安全的直链，禁止因下载域名不合适而切换到另一条链路。
	var endpoint s3Endpoint
	if grant.DownloadDomain != "" {
		if !httpsOrigin(grant.DownloadDomain) || grant.validateDownloadDomain() != nil {
			return "", domain.Problem("NO_ALLOWED_ROUTE", "download_domain", "测试上传需要 HTTPS 下载域名，请选择其他录制空间或联系管理员")
		}
	} else {
		endpoint, err = grant.parseS3Endpoint()
		if err != nil {
			return "", err
		}
	}
	resolver := RegionResolver{http: c.http}
	routes, err := resolver.Resolve(ctx, grant.AccessKey, grant.Bucket)
	if err != nil {
		return "", err
	}
	if routes.Upload == "" {
		return "", uploadFailure(grant, "upload_test_media", "missing_upload_route", 0)
	}
	if err := c.putRecording(ctx, grant, routes.Upload, key, contentType, media, ""); err != nil {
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
	if grant.DownloadDomain != "" {
		return nativeDownloadURL(grant, key, time.Now().Add(testMediaTTL)), nil
	}
	address, err := endpoint.presignTestMedia(ctx, grant, key, testMediaTTL)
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

// putRecording 共用录制根的单键只新增策略。公开样例另须校验回执中的发布指纹。
func (c *Client) putRecording(ctx context.Context, grant Connection, origin, key, contentType string, media storage.TestMedia, expectedHash string) error {
	operation := "upload_test_media"
	if expectedHash != "" {
		operation = "upload_sample"
	}
	policy, err := json.Marshal(testMediaPolicy{
		Scope:      grant.Bucket + ":" + key,
		Deadline:   time.Now().Add(15 * time.Minute).Unix(),
		InsertOnly: 1,
		MinSize:    media.Size,
		MaxSize:    media.Size,
	})
	if err != nil {
		return uploadFailure(grant, operation, "encode_policy", 0)
	}
	var envelope bytes.Buffer
	form := multipart.NewWriter(&envelope)
	if err := form.WriteField("token", grant.credentials().SignWithData(policy)); err != nil {
		return uploadFailure(grant, operation, "encode_token", 0)
	}
	if err := form.WriteField("key", key); err != nil {
		return uploadFailure(grant, operation, "encode_key", 0)
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="input.`+media.Format+`"`)
	header.Set("Content-Type", contentType)
	if _, err := form.CreatePart(header); err != nil {
		return uploadFailure(grant, operation, "encode_part", 0)
	}
	split := envelope.Len()
	if err := form.Close(); err != nil {
		return uploadFailure(grant, operation, "close_form", 0)
	}
	body := io.MultiReader(bytes.NewReader(envelope.Bytes()[:split]), media.Body, bytes.NewReader(envelope.Bytes()[split:]))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/", body)
	if err != nil {
		return uploadFailure(grant, operation, "request_preparation_failed", 0)
	}
	req.ContentLength = media.Size + int64(envelope.Len())
	req.Header.Set("Content-Type", form.FormDataContentType())
	client := *c.http
	client.Timeout = 10 * time.Minute
	response, err := client.Do(req)
	if err != nil {
		return uploadFailure(grant, operation, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return uploadFailure(grant, operation, "upload_rejected", response.StatusCode)
	}
	var receipt struct {
		Key  string `json:"key"`
		Hash string `json:"hash"`
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&receipt)
	hashMismatch := expectedHash != "" && receipt.Hash != expectedHash
	if err != nil || receipt.Key != key || receipt.Hash == "" || hashMismatch {
		return uploadFailure(grant, operation, "invalid_upload_receipt", response.StatusCode)
	}
	return nil
}

// uploadFailure 通过请求或命令结算关联连接和操作，只记录安全的阶段、原因和上游状态。
func uploadFailure(grant Connection, operation, reason string, status int) error {
	failure := storageFailure(grant, operation, "native", reason, status)
	if reason == "canceled" {
		return logging.Diagnose(context.Canceled, failure)
	}
	return logging.Diagnose(domain.Problem("STORAGE_UNAVAILABLE", "file", "七牛上传未确认，请检查录制空间写入权限和网络后重试"), failure)
}
