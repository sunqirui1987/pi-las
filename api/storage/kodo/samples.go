// 本文件限制公开样例只能写到当前工作台启用的录制根，禁止覆盖同名文件。
package kodo

import (
	"bytes"
	"context"
	"path"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// UploadSample 对确定的样例对象执行一次只新增上传，回执不确定时留待下次列举核实。
func (c *Client) UploadSample(ctx context.Context, workspace string, root storage.Location, object storage.Object, data []byte) error {
	relative, ok := strings.CutPrefix(object.Key, storage.SampleFolder(root).Prefix)
	recording := strings.HasPrefix(relative, "episodes/") || strings.HasPrefix(relative, "clips/")
	if !ok || !recording || root.Artifact != "" || !root.Valid() ||
		!storage.ValidKey(object.Key) || len(object.Key) > 750 ||
		object.Size != int64(len(data)) || object.Size <= 0 || object.Hash == "" {
		return domain.Problem("INVALID_INPUT", "file", "样例文件或目标路径无效")
	}
	format := strings.TrimPrefix(path.Ext(object.Key), ".")
	var contentType string
	switch format {
	case "mp4":
		contentType = "video/mp4"
	case "json":
		contentType = "application/json"
	case "md":
		contentType = "text/markdown"
	case "parquet":
		contentType = "application/octet-stream"
	default:
		return domain.Problem("INVALID_INPUT", "file", "样例文件类型无效")
	}
	grant, err := c.connection(ctx, workspace, root)
	if err != nil {
		return err
	}
	if grant.WorkspaceID != workspace || grant.Purpose != storage.Recording || grant.Location != root {
		return storage.NoReadRoute()
	}
	resolver := RegionResolver{http: c.http}
	routes, err := resolver.Resolve(ctx, grant.AccessKey, grant.Bucket)
	if err != nil {
		return err
	}
	if routes.Upload == "" {
		return uploadFailure(grant, "upload_sample", "missing_upload_route", 0)
	}
	media := storage.TestMedia{Format: format, Size: object.Size, Body: bytes.NewReader(data)}
	if err := c.putRecording(ctx, grant, routes.Upload, object.Key, contentType, media, object.Hash); err != nil {
		return err
	}
	// 管理端读回真实修订，上传中被撤销的连接不能结算成功。
	actual, err := c.PinObject(ctx, workspace, root, object.Key)
	if err != nil {
		return err
	}
	if actual.Size != object.Size || actual.Hash != object.Hash {
		return uploadFailure(grant, "upload_sample", "revision_mismatch", 0)
	}
	return nil
}

// SampleVideoURL 只向后台 LAS 任务提供已获准的公开单条短片，签名不进入运行快照。
func (c *Client) SampleVideoURL(ctx context.Context, workspace string, location storage.Location, object storage.Object) (string, error) {
	relative, ok := storage.SampleVideoPath(object)
	if !ok || location.Artifact != "" {
		return "", storage.NoReadRoute()
	}
	if err := c.Verify(ctx, workspace, location, object); err != nil {
		return "", err
	}
	grant, err := c.connection(ctx, workspace, location)
	if err != nil {
		return "", err
	}
	if grant.WorkspaceID != workspace || grant.Purpose != storage.Recording || object.Key != storage.SampleFolder(grant.Location).Prefix+relative {
		return "", storage.NoReadRoute()
	}
	if grant.DownloadDomain != "" {
		if !httpsOrigin(grant.DownloadDomain) || grant.validateDownloadDomain() != nil {
			return "", domain.Problem("NO_ALLOWED_ROUTE", "download_domain", "LAS 样例需要 HTTPS 下载域名")
		}
		return nativeDownloadURL(grant, object.Key, time.Now().Add(testMediaTTL)), nil
	}
	endpoint, err := grant.parseS3Endpoint()
	if err != nil {
		return "", err
	}
	address, err := endpoint.presignTestMedia(ctx, grant, object.Key, testMediaTTL)
	if err != nil {
		return "", uploadFailure(grant, "sign_sample_video", "sign_download", 0)
	}
	return address, nil
}
