// Package kodo 按项目、空间和目录授权访问七牛对象，不允许自动切换地址。
package kodo

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	qauth "github.com/qiniu/go-sdk/v7/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// Location 是对已授权空间和目录的引用，不含访问凭证。
type Location struct {
	ConnectionID string `json:"connection_id"`
	Bucket       string `json:"bucket"`
	Prefix       string `json:"prefix"`
}

// Connection 绑定共享源或专用结果根，原点由管理员分别授权。
type Connection struct {
	Project string
	Location
	ListOrigin     string
	StatOrigin     string
	UploadOrigin   string
	ResultOnly     bool
	AutomationRead bool
	DownloadOrigin string
	AccessKey      string
	SecretKey      string
}

// Grants 查询当前项目的目录授权，只有签名时才读取密钥。
type Grants interface {
	// ReadLocations 列出指定范围当前可直接选择的源目录，不返回签名材料。
	ReadLocations(context.Context, string) ([]Location, error)
	// ReadConnection 为精确位置重新检查读授权并返回服务端签名连接，拒绝越界或失效授权。
	ReadConnection(context.Context, string, Location) (Connection, error)
}

// Client 只连接获准的 HTTPS 原点，不跟随重定向。
type Client struct {
	grants Grants
	http   *http.Client
}

// NewClient 注入实时授权查询，不缓存目录或凭证。
func NewClient(grants Grants) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // 只使用管理站显式授权的链路。
	return &Client{
		grants: grants,
		http:   &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: denyRedirect},
	}
}

// Validate 校验范围、凭证和已解析路由，不请求云端。
func (c Connection) Validate() error {
	if err := c.ValidateLocation(); err != nil {
		return err
	}
	if c.UploadOrigin != "" && !httpsOrigin(c.UploadOrigin) {
		return domain.Problem("INVALID_INPUT", "upload_origin", "上传须指定 HTTPS 原点")
	}
	if c.ResultOnly && (c.UploadOrigin == "" || c.AutomationRead) {
		return domain.Problem("INVALID_INPUT", "result_only", "结果区必须支持上传，且不能用于自动化读取")
	}
	if !httpsOrigin(c.ListOrigin) || !httpsOrigin(c.StatOrigin) {
		return domain.Problem("INVALID_INPUT", "origin", "缺少有效的七牛列举或查验地址")
	}
	return nil
}

// ValidateLocation 在查找区域前校验用户提交的范围、下载地址及凭证格式。
func (c Connection) ValidateLocation() error {
	if c.Project == "" || !c.Location.Valid() || len(c.Bucket) > 63 || !validKey(c.Bucket) || strings.Contains(c.Bucket, "/") {
		return domain.Problem("INVALID_INPUT", "location", "请输入有效的空间和规范目录")
	}
	if _, err := c.downloadEndpoint(); err != nil {
		return err
	}
	if strings.TrimSpace(c.AccessKey) == "" || strings.TrimSpace(c.SecretKey) == "" ||
		len(c.AccessKey) > 256 || len(c.SecretKey) > 256 ||
		strings.ContainsFunc(c.AccessKey, unicode.IsSpace) || strings.ContainsFunc(c.SecretKey, unicode.IsSpace) ||
		strings.ContainsFunc(c.AccessKey, unicode.IsControl) || strings.ContainsFunc(c.SecretKey, unicode.IsControl) {
		return domain.Problem("INVALID_INPUT", "credentials", "请输入有效的存储访问凭证")
	}
	return nil
}

// denyRedirect 阻止将管理签名或读取令牌发送至其他地址。
func denyRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// Valid 校验目录引用，避免路径被存储网关规范化成另一个目录。
func (l Location) Valid() bool {
	return l.ConnectionID != "" && l.Bucket != "" && len(l.Prefix) <= 1024 &&
		strings.HasSuffix(l.Prefix, "/") && validKey(strings.TrimSuffix(l.Prefix, "/"))
}

// validKey 拒绝空、点路径和反斜线等存在代理解释差异的键。
func validKey(key string) bool {
	if strings.Contains(key, "\\") || strings.ContainsFunc(key, unicode.IsControl) {
		return false
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// httpsOrigin 拒绝由用户信息、路径或参数组成的隐式路由。
func httpsOrigin(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Hostname() != "" && parsed.User == nil && value == "https://"+parsed.Host
}

// AuthorizeRead 读取当前授权，不访问对象存储。
func (c *Client) AuthorizeRead(ctx context.Context, project string, location Location) error {
	_, err := c.connection(ctx, project, location)
	return err
}

// ReadLocations 返回项目可用的授权根，不返回原点和签名凭证。
func (c *Client) ReadLocations(ctx context.Context, project string) ([]Location, error) {
	return c.grants.ReadLocations(ctx, project)
}

// connection 拒绝非法引用，不在授权失败时寻找替代链路。
func (c *Client) connection(ctx context.Context, project string, location Location) (Connection, error) {
	if !location.Valid() {
		return Connection{}, NoReadRoute()
	}
	return c.grants.ReadConnection(ctx, project, location)
}

// NoReadRoute 返回不披露其他项目配置的拒绝响应。
func NoReadRoute() error {
	return domain.Problem("NO_ALLOWED_ROUTE", "location", "没有获准的目录读取路径")
}

// credentials 仅在发起授权存储请求时构造签名器。
func (c Connection) credentials() *qauth.Credentials {
	return qauth.New(c.AccessKey, c.SecretKey)
}
