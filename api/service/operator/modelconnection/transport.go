// 本文件限制模型连接的 URL、拨号和重定向。
package modelconnection

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
)

var (
	// errNonPublicModelAddress 区分网络策略阻断和普通连接失败，无地址信息。
	errNonPublicModelAddress = errors.New("服务解析到非公网地址")
	basePath                 = regexp.MustCompile("^(/[A-Za-z0-9._~-]+)*$")
	ipv6Public               = netip.MustParsePrefix("2000::/3")
	reservedModelNetworks    = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

// parseBaseURL 只接受无凭证的 HTTPS 服务前缀，拒绝非标准端口及歧义路径。
func parseBaseURL(value string) (*url.URL, error) {
	invalid := domain.Problem("INVALID_INPUT", "base_url", "请填写 HTTPS Base URL（默认 443 端口，不含凭证、查询或片段）")
	value = strings.TrimSpace(value)
	if len(value) > 2048 || strings.ContainsAny(value, "#%\\") {
		return nil, invalid
	}
	target, err := url.Parse(value)
	if err != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil || target.ForceQuery || target.RawQuery != "" {
		return nil, invalid
	}
	if strings.HasSuffix(target.Host, ":") || (target.Port() != "" && target.Port() != "443") {
		return nil, invalid
	}
	target.Path = strings.TrimSuffix(target.Path, "/")
	if target.Path != "" && (!basePath.MatchString(target.Path) || path.Clean(target.Path) != target.Path) {
		return nil, invalid
	}
	if ip, err := netip.ParseAddr(target.Hostname()); err == nil && !IsPublicIP(ip) {
		return nil, domain.Problem("NO_ALLOWED_ROUTE", "base_url", "服务连接仅允许公网 HTTPS 地址")
	}
	return target, nil
}

// PublicBaseURL 返回统一规范化的公网 HTTPS 前缀，实际拨号时仍复核解析地址。
func PublicBaseURL(value string) (string, error) {
	target, err := parseBaseURL(value)
	if err != nil {
		return "", err
	}
	return target.String(), nil
}

// SettingsBaseURL 校验管理员填写的是接口前缀，避免把模型请求发往错误的路径。
func SettingsBaseURL(value string) (string, error) {
	target, err := parseBaseURL(value)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(target.Path, "/chat/completions") {
		return "", domain.Problem("INVALID_INPUT", "base_url", "请填写接口前缀，不要包含 /chat/completions。")
	}
	if strings.EqualFold(target.Hostname(), "api.modelink.ai") && target.Path == "" {
		return "", domain.Problem("INVALID_INPUT", "base_url", "Modelink 的 API Base URL 缺少 /v1，请填写 https://api.modelink.ai/v1。")
	}
	return target.String(), nil
}

// RequestTimeout 是同步模型请求从连接到读完整个响应的总预算。
const RequestTimeout = 5 * time.Minute

// NewHTTPClient 限定每次模型请求的公网地址和超时，不使用代理或跟随重定向。
func NewHTTPClient() *http.Client {
	return &http.Client{
		Timeout: RequestTimeout,
		Transport: &http.Transport{
			DialContext: dialPublicModel, DisableKeepAlives: true,
			TLSHandshakeTimeout:    10 * time.Second,
			MaxResponseHeaderBytes: 16 << 10,
		},
		CheckRedirect: rejectModelRedirect,
	}
}

// rejectModelRedirect 保留原响应，防止视频和 API Key 转发至其他地址。
func rejectModelRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// dialPublicModel 检查全部解析结果，再按 IP 拨号，避免校验与连接之间二次解析。
func dialPublicModel(ctx context.Context, network, address string) (net.Conn, error) {
	// 独立限制解析和建连；剩余时间用于等待模型和读取结果。
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if err := validateModelAddresses(addresses); err != nil {
		return nil, err
	}
	dialer := net.Dialer{}
	var dialErr error
	for _, ip := range addresses {
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return connection, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dialErr = err
	}
	return nil, dialErr
}

// DeniedAddress 判断解析是否触发公网约束，不返回解析出的任何地址。
func DeniedAddress(err error) bool {
	return errors.Is(err, errNonPublicModelAddress)
}

// validateModelAddresses 拒绝空解析和混合地址，避免回退时拨到内网。
func validateModelAddresses(addresses []netip.Addr) error {
	if len(addresses) == 0 {
		return errors.New("服务无可用地址")
	}
	for _, ip := range addresses {
		if !IsPublicIP(ip) {
			return errNonPublicModelAddress
		}
	}
	return nil
}

// IsPublicIP 用于模型拨号和媒体地址检查，排除私网、回环、链路本地、文档地址和 IPv6 转换网段。
func IsPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !ipv6Public.Contains(ip)) {
		return false
	}
	for _, prefix := range reservedModelNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
