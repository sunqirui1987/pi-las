// 本文件实现七牛对象列举、修订核对与有界下载。
package kodo

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// objectMetadata 解码七牛 list 和 stat 使用的对象修订字段。
type objectMetadata struct {
	Key     string `json:"key"`
	Hash    string `json:"hash"`
	PutTime int64  `json:"putTime"`
	Size    int64  `json:"fsize"`
}

// objectPage 是七牛 list 的分页响应。
type objectPage struct {
	Items  []objectMetadata `json:"items"`
	Marker string           `json:"marker"`
}

// List 返回一页可用于固定修订的对象；不接受越出授权前缀的响应。
func (c *Client) List(ctx context.Context, workspaceID string, location storage.Location, marker string) ([]storage.Object, string, error) {
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return nil, "", err
	}
	query := url.Values{"bucket": {location.Bucket}, "prefix": {location.Prefix}, "marker": {marker}, "limit": {"1000"}}
	var page objectPage
	if err := c.manage(ctx, grant, grant.ListOrigin, "列出对象", "list", "/list?"+query.Encode(), &page); err != nil {
		return nil, "", err
	}
	var objects []storage.Object
	if page.Items != nil {
		objects = make([]storage.Object, 0, len(page.Items))
	}
	for _, object := range page.Items {
		if !strings.HasPrefix(object.Key, location.Prefix) {
			return nil, "", storageReadError(grant, "校验对象列表", "list", "out_of_scope_response", http.StatusOK)
		}
		// 测试上传不能改变登记在同一个授权根的录制修订。
		if strings.HasPrefix(object.Key, grant.Prefix+storage.TestMediaPrefix) {
			continue
		}
		objects = append(objects, storage.Object(object))
	}
	return objects, page.Marker, nil
}

// Verify 拒绝同名替换、删除或重新上传的对象，不改用新对象。
func (c *Client) Verify(ctx context.Context, workspaceID string, location storage.Location, object storage.Object) error {
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(object.Key, location.Prefix) || !storage.ValidKey(object.Key) || object.Hash == "" || object.PutTime <= 0 || object.Size < 0 {
		return domain.Problem("INVALID_INPUT", "object", "对象没有有效的快照修订")
	}
	actual, err := c.stat(ctx, grant, object.Key)
	if err != nil {
		return err
	}
	if actual.Hash != object.Hash || actual.PutTime != object.PutTime || actual.Size != object.Size {
		return logging.Diagnose(revisionChanged(), storageFailure(grant, "校验对象修订", "stat", "revision_mismatch", http.StatusOK))
	}
	return nil
}

// PinObject 在精确目录内固定一个规范对象键的修订，不列举目录或下载正文。
func (c *Client) PinObject(ctx context.Context, workspaceID string, location storage.Location, key string) (storage.Object, error) {
	if len(key) > 1024 || !storage.ValidKey(key) || !strings.HasPrefix(key, location.Prefix) {
		return storage.Object{}, domain.Problem("INVALID_INPUT", "object_key", "请选择授权目录内的有效对象键")
	}
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return storage.Object{}, err
	}
	object, err := c.stat(ctx, grant, key)
	if err != nil {
		return storage.Object{}, err
	}
	if object.Hash == "" || object.PutTime <= 0 || object.Size <= 0 {
		return storage.Object{}, revisionChanged()
	}
	object.Key = key
	return object, nil
}

// stat 按已授权的对象键取回实际修订。
func (c *Client) stat(ctx context.Context, grant Connection, key string) (storage.Object, error) {
	entry := base64.URLEncoding.EncodeToString([]byte(grant.Bucket + ":" + key))
	var actual objectMetadata
	err := c.manage(ctx, grant, grant.StatOrigin, "校验对象修订", "stat", "/stat/"+entry, &actual)
	return storage.Object(actual), err
}

// ReadSmall 有界读取结构化对象。前后校验管理侧修订，响应指纹不符时不返回正文。
func (c *Client) ReadSmall(ctx context.Context, workspaceID string, location storage.Location, object storage.Object, maxBytes int64) ([]byte, error) {
	var body bytes.Buffer
	err := c.ReadStream(ctx, workspaceID, location, object, maxBytes, func(reader io.Reader) error {
		_, err := body.ReadFrom(reader)
		return err
	})
	if err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}

// ReadStream 在两次修订校验之间逐段读取。回调只能暂存数据，整个调用成功前不得发布。
func (c *Client) ReadStream(ctx context.Context, workspaceID string, location storage.Location, object storage.Object, maxBytes int64, consume func(io.Reader) error) error {
	if object.Size < 0 || object.Size > maxBytes || object.Size == math.MaxInt64 {
		return domain.Problem("DATASET_LIMIT", "object", "结构化对象超过读取上限")
	}
	if err := c.Verify(ctx, workspaceID, location, object); err != nil {
		return err
	}
	response, grant, route, err := c.download(ctx, workspaceID, location, object, http.MethodGet)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	bounded := &io.LimitedReader{R: response.Body, N: object.Size + 1}
	var reader io.Reader = bounded
	var digest *contentDigest
	if route == "s3" {
		digest = newContentDigest()
		reader = io.TeeReader(reader, digest)
	}
	// 解码器可能在容器尾标处停止，仍需校验剩余字节及确切长度。
	if err := consume(reader); err != nil {
		var problem *domain.Error
		if errors.As(err, &problem) {
			return err
		}
		return storageReadError(grant, "读取对象正文", route, logging.NetworkReason(err), response.StatusCode)
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return storageReadError(grant, "读取对象正文", route, logging.NetworkReason(err), response.StatusCode)
	}
	if bounded.N != 1 {
		return storageReadError(grant, "读取对象正文", route, "size_mismatch", response.StatusCode)
	}
	if digest != nil {
		if err := verifyS3Content(response, object, digest.finish()); err != nil {
			return logging.Diagnose(err, storageFailure(grant, "校验对象正文", route, "fingerprint_mismatch", response.StatusCode))
		}
	}
	return c.Verify(ctx, workspaceID, location, object)
}

// CheckMedia 验证管理侧修订和下载端响应，不下载完整媒体或向浏览器交付签名。
func (c *Client) CheckMedia(ctx context.Context, workspaceID string, location storage.Location, object storage.Object) error {
	if err := c.Verify(ctx, workspaceID, location, object); err != nil {
		return err
	}
	response, grant, route, err := c.download(ctx, workspaceID, location, object, http.MethodHead)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.ContentLength != object.Size {
		return logging.Diagnose(revisionChanged(), storageFailure(grant, "检查媒体下载地址", route, "size_mismatch", response.StatusCode))
	}
	if route == "s3" {
		return c.Verify(ctx, workspaceID, location, object)
	}
	return nil
}

// download 按实时授权选择签名协议，返回读到的响应、已授权连接和路由；调用者关闭 Body。
func (c *Client) download(ctx context.Context, workspaceID string, location storage.Location, object storage.Object, method string) (*http.Response, Connection, string, error) {
	return c.downloadRange(ctx, workspaceID, location, object, method, "")
}

// downloadRange 只对已授权的对象请求内部构造的单一字节范围。
func (c *Client) downloadRange(ctx context.Context, workspaceID string, location storage.Location, object storage.Object, method, interval string) (*http.Response, Connection, string, error) {
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return nil, Connection{}, "", err
	}
	operation := "下载对象"
	if method == http.MethodHead {
		operation = "检查媒体下载地址"
	}
	// 下载域名由管理员显式选择；请求失败时不会改用另一个地址。
	route := downloadRoute(grant)
	var request *http.Request
	if route == "s3" {
		endpoint, parseErr := grant.parseS3Endpoint()
		if parseErr != nil {
			return nil, Connection{}, "", downloadRouteError(grant, operation, route, "invalid_configuration")
		}
		request, err = endpoint.request(ctx, grant, object.Key, method)
	} else {
		if err := grant.validateDownloadDomain(); err != nil {
			return nil, Connection{}, "", downloadRouteError(grant, operation, route, "invalid_configuration")
		}
		request, err = nativeDownloadRequest(ctx, grant, object, method)
	}
	if err != nil {
		return nil, Connection{}, "", downloadRouteError(grant, operation, route, "request_preparation_failed")
	}
	if interval != "" {
		request.Header.Set("Range", "bytes="+interval)
	}
	client := *c.http
	// 完整录制和结果对象允许较长的正文传输，管理请求仍保持短超时。
	if method == http.MethodGet && object.Size > 8<<20 {
		client.Timeout = 2 * time.Minute
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, Connection{}, "", downloadConnectionError(grant, operation, route, err)
	}
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusPreconditionFailed {
		response.Body.Close()
		return nil, Connection{}, "", logging.Diagnose(revisionChanged(), storageFailure(grant, operation, route, "upstream_revision_changed", response.StatusCode))
	}
	expected := http.StatusOK
	if interval != "" {
		expected = http.StatusPartialContent
	}
	if response.StatusCode != expected {
		response.Body.Close()
		return nil, Connection{}, "", storageReadError(grant, operation, route, "upstream_status", response.StatusCode)
	}
	if route != "s3" && !matchesNativeETag(response.Header.Get("ETag"), object.Hash) {
		response.Body.Close()
		return nil, Connection{}, "", logging.Diagnose(revisionChanged(), storageFailure(grant, operation, route, "fingerprint_mismatch", response.StatusCode))
	}
	return response, grant, route, nil
}

// nativeDownloadRequest 保留原生下载令牌和快照条件；不用于 S3 端点。
func nativeDownloadRequest(ctx context.Context, grant Connection, object storage.Object, method string) (*http.Request, error) {
	address := nativeDownloadURL(grant, object.Key, time.Now().Add(time.Minute))
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("If-Match", strconv.Quote(object.Hash))
	request.Header.Set("Accept-Encoding", "identity")
	return request, nil
}

// nativeDownloadURL 为已授权的单键签发只读地址；调用者自行限定有效期。
func nativeDownloadURL(grant Connection, key string, expires time.Time) string {
	path := url.URL{Path: "/" + key}
	signed := grant.DownloadDomain + path.EscapedPath() + "?e=" + strconv.FormatInt(expires.Unix(), 10)
	return signed + "&token=" + url.QueryEscape(grant.credentials().Sign([]byte(signed)))
}

// matchesNativeETag 只校验七牛原生下载返回的 Hash，不用于 S3 ETag。
func matchesNativeETag(etag, hash string) bool {
	return etag == hash || etag == strconv.Quote(hash)
}

// manage 发送由已配置原点签名的管理请求，不返回远端错误正文。
func (c *Client) manage(ctx context.Context, grant Connection, origin, operation, route, path string, value any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if err != nil {
		return storageReadError(grant, operation, route, "invalid_configuration", 0)
	}
	signature, err := grant.credentials().SignRequestV2(request)
	if err != nil {
		return storageReadError(grant, operation, route, "signing_failed", 0)
	}
	request.Header.Set("Authorization", "Qiniu "+signature)
	response, err := c.http.Do(request)
	if err != nil {
		return storageReadError(grant, operation, route, logging.NetworkReason(err), 0)
	}
	defer response.Body.Close()
	if response.StatusCode == 612 && route == "stat" { // Kodo 612 表示资源不存在。
		return logging.Diagnose(revisionChanged(), storageFailure(grant, operation, route, "upstream_revision_changed", response.StatusCode))
	}
	if response.StatusCode != http.StatusOK {
		return storageReadError(grant, operation, route, "upstream_status", response.StatusCode)
	}
	const maxManagementBytes = 4 << 20
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxManagementBytes))
	if err := decoder.Decode(value); err != nil {
		return storageReadError(grant, operation, route, responseReadReason(err), response.StatusCode)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return storageReadError(grant, operation, route, responseReadReason(err), response.StatusCode)
	}
	return nil
}

// revisionChanged 返回不包含私有地址或对象内容的修订错误。
func revisionChanged() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "快照对应的原始对象修订已不可读")
}

// ReadRange 只允许解析器读取不超过 64 KiB 的已授权对象区间，禁止忽略范围从头加载大文件。
func (c *Client) ReadRange(ctx context.Context, workspace string, location storage.Location, object storage.Object, offset, length int64) ([]byte, error) {
	if offset < 0 || length < 1 || length > 64<<10 || offset > object.Size-length {
		return nil, domain.Problem("INVALID_INPUT", "object", "容器读取范围无效")
	}
	if length == object.Size {
		return c.ReadSmall(ctx, workspace, location, object, length)
	}
	if err := c.Verify(ctx, workspace, location, object); err != nil {
		return nil, err
	}
	interval := fmt.Sprintf("%d-%d", offset, offset+length-1)
	response, grant, route, err := c.downloadRange(ctx, workspace, location, object, http.MethodGet, interval)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	expected := fmt.Sprintf("bytes %s/%d", interval, object.Size)
	if response.Header.Get("Content-Range") != expected || response.ContentLength != length {
		return nil, storageReadError(grant, "验证容器字节范围", route, "size_mismatch", response.StatusCode)
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(response.Body, data); err != nil {
		return nil, storageReadError(grant, "读取容器区间", route, logging.NetworkReason(err), response.StatusCode)
	}
	return data, c.Verify(ctx, workspace, location, object)
}
