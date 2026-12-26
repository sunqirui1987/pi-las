// Package managedagents 负责七牛会话、事件和工具声明的传输，不决定业务权限。
package managedagents

import (
	"crypto/tls"
	"errors"
	"net/http"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const jsonResponseLimit = 1 << 20

// Config 固定平台上游智能体版本和环境。
type Config struct {
	BaseURL       string
	APIKey        string
	AgentID       string
	Version       int
	EnvironmentID string
}

// Client 只向配置地址发送凭证，不重定向或自动重放未知结果。
type Client struct {
	config Config
	sdk    anthropic.Client
}

// NewClient 创建使用系统信任根的七牛适配器，不发起网络请求。
func NewClient(config Config) *Client {
	return NewClientWithTLS(config, nil)
}

// NewClientWithTLS 可为明确的测试端点注入信任根。
func NewClientWithTLS(config Config, tlsConfig *tls.Config) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if tlsConfig != nil {
		transport.TLSClientConfig = tlsConfig.Clone()
	}
	transport.ResponseHeaderTimeout = 15 * time.Second
	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	sdk := anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithBaseURL(config.BaseURL),
		option.WithAPIKey(config.APIKey),
		option.WithHTTPClient(httpClient),
		option.WithMaxRetries(0),
		option.WithMiddleware(boundResponse),
	)
	return &Client{config: config, sdk: sdk}
}

// boundResponse 拒绝非 HTTPS 和非 2xx；不把上游错误原文交给 SDK 或业务层。
func boundResponse(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host == "" {
		return nil, errors.New("七牛请求必须使用 HTTPS")
	}
	resp, err := next(req)
	if err != nil {
		return nil, errors.New("暂时无法连接七牛AI智能体")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, &responseStatus{code: resp.StatusCode}
	}
	if req.Header.Get("Accept") != "text/event-stream" {
		limit := int64(jsonResponseLimit)
		if req.Context().Value(testEvidenceEventKey{}) == true {
			limit = testEventResponseLimit
		}
		resp.Body = http.MaxBytesReader(nil, resp.Body, limit)
	}
	return resp, nil
}

// responseStatus 保留可用于判断是否明确拒绝的状态码，不保留任何响应数据。
type responseStatus struct{ code int }

// Error 不暴露上游响应原文。
func (e *responseStatus) Error() string {
	return "七牛未接受请求"
}
