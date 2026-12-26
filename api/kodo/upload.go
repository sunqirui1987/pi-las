// 本文件仅允许在管理员指定的原点新增单个对象，不授予覆盖或删除能力。
package kodo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// uploadPolicy 固定单键、字节上限及仅新增约束。
type uploadPolicy struct {
	Scope      string `json:"scope"`
	Deadline   int64  `json:"deadline"`
	InsertOnly int    `json:"insertOnly"`
	Limit      int    `json:"fsizeLimit"`
}

// Put 在历史交付任务的授权目录内新增归档，自动处理必须另获读取授权。
func (c *Client) Put(ctx context.Context, owner string, loc Location, key string, body []byte) (Object, error) {
	g, err := c.connection(ctx, owner, loc)
	if err != nil {
		return Object{}, err
	}
	allowed := g.AutomationRead && httpsOrigin(g.UploadOrigin)
	validTarget := strings.HasPrefix(key, loc.Prefix) && validKey(key) && len(key) <= 1000
	if !allowed || !validTarget || len(body) == 0 {
		return Object{}, domain.Problem("NO_ALLOWED_ROUTE", "location", "请检查上传原点、自动化读取授权与对象路径")
	}
	return c.putObject(ctx, g, loc.Bucket, key, body)
}

// putObject 按已授权的单键策略上传并复核对象，不覆盖现有对象。
func (c *Client) putObject(ctx context.Context, g Connection, bucket, key string, body []byte) (Object, error) {
	policy, err := json.Marshal(uploadPolicy{
		Scope:      bucket + ":" + key,
		Deadline:   time.Now().Add(3 * time.Minute).Unix(),
		InsertOnly: 1,
		Limit:      len(body),
	})
	if err != nil {
		return Object{}, err
	}
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	if err := writer.WriteField("token", g.credentials().SignWithData(policy)); err != nil {
		return Object{}, storageError()
	}
	if err := writer.WriteField("key", key); err != nil {
		return Object{}, storageError()
	}
	part, err := writer.CreateFormFile("file", "object")
	if err != nil {
		return Object{}, storageError()
	}
	if _, err := part.Write(body); err != nil {
		return Object{}, storageError()
	}
	if err := writer.Close(); err != nil {
		return Object{}, storageError()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.UploadOrigin+"/", &form)
	if err != nil {
		return Object{}, storageError()
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := *c.http
	client.Timeout = 2 * time.Minute
	res, err := client.Do(req)
	if err != nil {
		return Object{}, storageError()
	}
	defer res.Body.Close()
	var uploaded Object
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&uploaded) != nil || uploaded.Key != key || uploaded.Hash == "" {
		return Object{}, domain.Problem("STORAGE_UNAVAILABLE", "upload", "对象新增失败，请检查上传区域和写入权限")
	}
	actual, err := c.stat(ctx, g, key)
	if err != nil {
		return Object{}, err
	}
	if actual.Hash != uploaded.Hash || actual.Size != int64(len(body)) || actual.PutTime <= 0 {
		return Object{}, revisionChanged()
	}
	actual.Key = key
	return actual, nil
}
