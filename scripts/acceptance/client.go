// Package acceptance 通过已有控制台接口执行批量验收，不记录业务正文、地址或凭证。
package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// Config 是验收专用的 YAML，云凭证只在对应连接缺失时发送至管理端。
type Config struct {
	Gateway      string
	Origin       string
	Email        string
	Password     string
	Confirm      bool   `yaml:"confirm_external"`
	Video        string `yaml:"video_url"`
	QualityVideo string `yaml:"quality_video_url"`
	DatasetID    string `yaml:"dataset_id"`
	Camera       string
	Model        Model
	LASKey       string `yaml:"las_default_api_key"`
	Recording    Bucket
	Result       Bucket
}

// Model 提供首次配置和视频模型缺省值。
type Model struct {
	BaseURL string `yaml:"base_url" json:"base_url"`
	Key     string `yaml:"api_key" json:"api_key"`
	Default string `yaml:"default_model" json:"default_model"`
}

// Bucket 只为指定七牛目录创建授权，不扩大已有连接的范围。
type Bucket struct {
	Bucket   string
	Prefix   string
	Domain   string `yaml:"download_domain"`
	Endpoint string `yaml:"s3_endpoint"`
	Access   string `yaml:"access_key"`
	Secret   string `yaml:"secret_key"`
}

// suite 只在一次执行中持有管理员会话和验收进度。
type suite struct {
	cfg            Config
	http           *http.Client
	log            io.Writer
	interval       time.Duration
	passed, failed int
}

// validOrigin 限制管理请求使用 HTTPS 或回环 HTTP，拒绝路径和内嵌认证。
func validOrigin(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Scheme+"://"+u.Host != value {
		return false
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	return u.Scheme == "https" || (u.Scheme == "http" && local)
}

// validate 在登录前检查授权及媒体地址，防止签名内容写入共享画布。
func (c Config) validate() error {
	if !validOrigin(c.Gateway) || !validOrigin(c.Origin) || c.Email == "" || c.Password == "" || !c.Confirm {
		return errors.New("请填写 configs/acceptance.yaml 的网关、原点、管理员账号和密码，并明确设置 confirm_external 批准本轮外发")
	}
	for _, video := range []string{c.Video, c.QualityVideo} {
		host, err := modelconnection.MediaHost(video, false)
		if err != nil || strings.ContainsAny(video, "?#") || strings.HasSuffix(host, ".volces.com") {
			return errors.New("请提供七牛可公开读取的 HTTPS 样片直链，不能带签名或查询参数")
		}
	}
	if c.DatasetID != "" && !operator.ValidIdentifier(c.DatasetID) {
		return errors.New("dataset_id 无效")
	}
	if c.DatasetID == "" && (c.Recording.Bucket == "" || c.Recording.Prefix == "") {
		return errors.New("请指定 dataset_id 或 recording 的空间和录制目录")
	}
	if c.Result.Bucket == "" || c.Result.Prefix == "" {
		return errors.New("请指定 result 的空间和结果目录")
	}
	return nil
}

// safeCode 只允许日志出现固定形态的错误码或平台排查编号。
var safeCode = regexp.MustCompile(`^([A-Z][A-Z0-9_]{0,63}|req_[a-f0-9]{32}|0)$`)

// diagnostic 隔离上游返回的非标准错误。
func diagnostic(value string) string {
	if safeCode.MatchString(value) {
		return value
	}
	return "UNKNOWN"
}

// request 不跟随重定向或重提写请求。每次逻辑受理使用新键，取得编号后只读原回执。
func (s *suite) request(ctx context.Context, method, path string, input, output any, status int) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return errors.New("请求编码失败")
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.Gateway+"/internal/"+path, body)
	if err != nil {
		return errors.New("无法构造验收请求")
	}
	// 禁止传输层在复用连接中断时重放有正文的请求。
	req.GetBody = nil
	req.Header.Set("Origin", s.cfg.Origin)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if status == 202 || path == "datasets" && method == "POST" {
		req.Header.Set("Idempotency-Key", domain.ID("verify_"))
	}
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("网关连接或响应超时，请核对任务中心，未自动重提")
	}
	defer resp.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode != status {
		var p domain.Error
		if err := decoder.Decode(&p); err != nil {
			return fmt.Errorf("HTTP %d，未收到平台错误回执", resp.StatusCode)
		}
		return fmt.Errorf("HTTP %d %s %s", resp.StatusCode, diagnostic(p.Code), diagnostic(p.RequestID))
	}
	if output != nil && decoder.Decode(output) != nil {
		return errors.New("回执格式或大小异常")
	}
	return nil
}

// newSuite 隔离会话，不使用外部代理；测试可注入本地 TLS 传输。
func newSuite(c Config, transport http.RoundTripper, out io.Writer) (*suite, error) {
	if c.QualityVideo == "" {
		c.QualityVideo = c.Video
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, errors.New("创建验收会话失败")
	}
	if transport == nil {
		direct := http.DefaultTransport.(*http.Transport).Clone()
		direct.Proxy = nil
		transport = direct
	}
	client := &http.Client{
		Jar:       jar,
		Transport: transport,
		Timeout:   5 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &suite{
		cfg:      c,
		http:     client,
		log:      out,
		interval: 2 * time.Second,
	}, nil
}
