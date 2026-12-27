package kodo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// Object 固定 Kodo 对象的内容指纹、上传时间及字节数。
type Object struct {
	Key     string `json:"key"`
	Hash    string `json:"hash"`
	PutTime int64  `json:"putTime"`
	Size    int64  `json:"fsize"`
}

// objectPage 是七牛 list 的分页响应。
type objectPage struct {
	Items  []Object `json:"items"`
	Marker string   `json:"marker"`
}

// List 返回一页可用于固定修订的对象；不接受越出授权前缀的响应。
func (c *Client) List(ctx context.Context, workspaceID string, location Location, marker string) ([]Object, string, error) {
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return nil, "", err
	}
	query := url.Values{"bucket": {location.Bucket}, "prefix": {location.Prefix}, "marker": {marker}, "limit": {"1000"}}
	var page objectPage
	if err := c.manage(ctx, grant, grant.ListOrigin, "列出对象", "/list?"+query.Encode(), &page); err != nil {
		return nil, "", err
	}
	for _, object := range page.Items {
		if !strings.HasPrefix(object.Key, location.Prefix) {
			return nil, "", storageReadError("校验对象列表", 0)
		}
	}
	return page.Items, page.Marker, nil
}

// Verify 拒绝同名替换、删除或重新上传的对象，不改用新对象。
func (c *Client) Verify(ctx context.Context, workspaceID string, location Location, object Object) error {
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(object.Key, location.Prefix) || !validKey(object.Key) || object.Hash == "" || object.PutTime <= 0 || object.Size < 0 {
		return domain.Problem("INVALID_INPUT", "object", "对象没有有效的快照修订")
	}
	actual, err := c.stat(ctx, grant, object.Key)
	if err != nil {
		return err
	}
	if actual.Hash != object.Hash || actual.PutTime != object.PutTime || actual.Size != object.Size {
		return revisionChanged()
	}
	return nil
}

// stat 按已授权的对象键取回实际修订。
func (c *Client) stat(ctx context.Context, grant Connection, key string) (Object, error) {
	entry := base64.URLEncoding.EncodeToString([]byte(grant.Bucket + ":" + key))
	var actual Object
	err := c.manage(ctx, grant, grant.StatOrigin, "校验对象修订", "/stat/"+entry, &actual)
	return actual, err
}

// ReadSmall 有界读取结构化对象。前后校验管理侧修订，响应指纹不符时不返回正文。
func (c *Client) ReadSmall(ctx context.Context, workspaceID string, location Location, object Object, maxBytes int64) ([]byte, error) {
	if object.Size > maxBytes {
		return nil, domain.Problem("DATASET_LIMIT", "object", "结构化对象超过读取上限")
	}
	if err := c.Verify(ctx, workspaceID, location, object); err != nil {
		return nil, err
	}
	response, isS3, err := c.download(ctx, workspaceID, location, object, http.MethodGet)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, object.Size+1))
	if err != nil || int64(len(body)) != object.Size {
		return nil, storageReadError("读取对象正文", 0)
	}
	if isS3 {
		if err := verifyS3Content(response, object, body); err != nil {
			return nil, err
		}
	}
	if err := c.Verify(ctx, workspaceID, location, object); err != nil {
		return nil, err
	}
	return body, nil
}

// CheckMedia 验证管理侧修订和下载端响应，不下载完整媒体或向浏览器交付签名。
func (c *Client) CheckMedia(ctx context.Context, workspaceID string, location Location, object Object) error {
	if err := c.Verify(ctx, workspaceID, location, object); err != nil {
		return err
	}
	response, isS3, err := c.download(ctx, workspaceID, location, object, http.MethodHead)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.ContentLength != object.Size {
		return revisionChanged()
	}
	if isS3 {
		return c.Verify(ctx, workspaceID, location, object)
	}
	return nil
}

// download 按实时授权选择签名协议；第二个返回值表示 S3，调用者关闭成功响应的 Body。
func (c *Client) download(ctx context.Context, workspaceID string, location Location, object Object, method string) (*http.Response, bool, error) {
	grant, err := c.connection(ctx, workspaceID, location)
	if err != nil {
		return nil, false, err
	}
	operation := "下载对象"
	if method == http.MethodHead {
		operation = "检查媒体下载地址"
	}
	// 下载域名由管理员显式选择；请求失败时不会改用另一个地址。
	isS3 := grant.DownloadDomain == ""
	var request *http.Request
	if isS3 {
		endpoint, parseErr := grant.parseS3Endpoint()
		if parseErr != nil {
			return nil, false, downloadRouteError(operation, isS3)
		}
		request, err = endpoint.request(ctx, grant, object.Key, method)
	} else {
		if err := grant.validateDownloadDomain(); err != nil {
			return nil, false, downloadRouteError(operation, isS3)
		}
		request, err = nativeDownloadRequest(ctx, grant, object, method)
	}
	if err != nil {
		return nil, false, downloadRouteError(operation, isS3)
	}
	client := *c.http
	// 完整录制和结果对象允许较长的正文传输，管理请求仍保持短超时。
	if method == http.MethodGet && object.Size > 8<<20 {
		client.Timeout = 2 * time.Minute
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, false, downloadConnectionError(operation, isS3, err)
	}
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusPreconditionFailed {
		response.Body.Close()
		return nil, false, revisionChanged()
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, false, storageReadError(operation, response.StatusCode)
	}
	if !isS3 && !matchesNativeETag(response.Header.Get("ETag"), object.Hash) {
		response.Body.Close()
		return nil, false, revisionChanged()
	}
	return response, isS3, nil
}

// nativeDownloadRequest 保留原生下载令牌和快照条件；不用于 S3 端点。
func nativeDownloadRequest(ctx context.Context, grant Connection, object Object, method string) (*http.Request, error) {
	path := url.URL{Path: "/" + object.Key}
	signed := grant.DownloadDomain + path.EscapedPath() + "?e=" + strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10)
	address := signed + "&token=" + url.QueryEscape(grant.credentials().Sign([]byte(signed)))
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("If-Match", strconv.Quote(object.Hash))
	request.Header.Set("Accept-Encoding", "identity")
	return request, nil
}

// matchesNativeETag 只校验七牛原生下载返回的 Hash，不用于 S3 ETag。
func matchesNativeETag(etag, hash string) bool {
	return etag == hash || etag == strconv.Quote(hash)
}

// manage 发送由已配置原点签名的管理请求，不返回远端错误正文。
func (c *Client) manage(ctx context.Context, grant Connection, origin, operation, route string, value any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+route, nil)
	if err != nil {
		return storageReadError(operation, 0)
	}
	signature, err := grant.credentials().SignRequestV2(request)
	if err != nil {
		return storageReadError(operation, 0)
	}
	request.Header.Set("Authorization", "Qiniu "+signature)
	response, err := c.http.Do(request)
	if err != nil {
		return storageReadError(operation, 0)
	}
	defer response.Body.Close()
	if response.StatusCode == 612 && strings.HasPrefix(route, "/stat/") { // Kodo 612 表示资源不存在。
		return revisionChanged()
	}
	if response.StatusCode != http.StatusOK {
		return storageReadError(operation, response.StatusCode)
	}
	const maxManagementBytes = 4 << 20
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxManagementBytes))
	if err := decoder.Decode(value); err != nil {
		return storageReadError(operation, 0)
	}
	var trailing any
	if !errors.Is(decoder.Decode(&trailing), io.EOF) {
		return storageReadError(operation, 0)
	}
	return nil
}

// revisionChanged 返回不包含私有地址或对象内容的修订错误。
func revisionChanged() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "快照对应的原始对象修订已不可读")
}

// storageReadError 只保留固定操作名和 HTTP 状态，不暴露上游正文、地址或签名。
func storageReadError(operation string, status int) error {
	message := "存储读取失败：" + operation
	if status > 0 {
		message += fmt.Sprintf("（HTTP %d）", status)
	}
	return domain.Problem("STORAGE_UNAVAILABLE", "location", message)
}
