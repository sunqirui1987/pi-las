// 本文件仅为录制根内固定修订的 MP4 签发临时 GET 地址，不下载视频。
package kodo

import (
	"context"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// playbackTTL 限制权限撤销后已签发地址仍可使用的时间。
const playbackTTL = time.Hour

// PlaybackURL 校验当前机位对象，返回完整分片地址和到期 Unix 秒。Range 留给浏览器决定。
func (c *Client) PlaybackURL(ctx context.Context, workspace string, location storage.Location, object storage.Object) (string, int64, error) {
	if location.Artifact != "" || !strings.HasPrefix(object.Key, location.Prefix+"videos/") || !strings.HasSuffix(object.Key, ".mp4") || object.Size <= 0 {
		return "", 0, storage.NoReadRoute()
	}
	if err := c.Verify(ctx, workspace, location, object); err != nil {
		return "", 0, err
	}
	// 管理请求期间可能撤销授权，签发前重新读取启用的录制连接。
	grant, err := c.connection(ctx, workspace, location)
	if err != nil {
		return "", 0, err
	}
	if grant.WorkspaceID != workspace || grant.Purpose != storage.Recording {
		return "", 0, storage.NoReadRoute()
	}
	expires := time.Now().Add(playbackTTL)
	const operation = "签发视频播放地址"
	var endpoint s3Endpoint
	if grant.DownloadDomain != "" {
		if err := grant.validateDownloadDomain(); err != nil {
			return "", 0, downloadRouteError(grant, operation, "native", "invalid_configuration")
		}
		// 只有与当前空间匹配的官方 S3 原点使用 SigV4。自定义访问域名按原协议签发单对象地址。
		endpoint, err = grant.parseS3Origin(grant.DownloadDomain)
		if err != nil {
			return nativeDownloadURL(grant, object.Key, expires), expires.Unix(), nil
		}
	} else {
		endpoint, err = grant.parseS3Endpoint()
		if err != nil {
			return "", 0, downloadRouteError(grant, operation, "s3", "invalid_configuration")
		}
	}
	address, err := endpoint.presignGet(ctx, grant, object.Key, playbackTTL)
	if err != nil {
		return "", 0, downloadRouteError(grant, operation, "s3", "sign_download")
	}
	return address, expires.Unix(), nil
}
