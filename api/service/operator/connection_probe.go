// 本文件只探测普通算子的公开健康接口，不执行算子或发送业务数据。
package operator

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

// ConnectionProbeInput 只接受待测试的服务前缀。
type ConnectionProbeInput struct {
	BaseURL string `json:"base_url"`
}

const (
	// probeTimeout 限制解析 DNS、TLS 握手和读取响应头的总时间。
	probeTimeout = 5 * time.Second
	// healthPath 固定追加到 Base URL，不允许表单选择探测路径。
	healthPath = "/healthz"
)

var (
	basePath              = regexp.MustCompile("^(/[A-Za-z0-9._~-]+)*$")
	ipv6Public            = netip.MustParsePrefix("2000::/3")
	reservedProbeNetworks = []netip.Prefix{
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
	if ip, err := netip.ParseAddr(target.Hostname()); err == nil && !isPublicProbeIP(ip) {
		return nil, domain.Problem("NO_ALLOWED_ROUTE", "base_url", "普通 API 健康测试仅允许公网 HTTPS 地址")
	}
	return target, nil
}

// TestConnection 只判断固定健康接口是否响应 200 或 204，不保存版本或响应体。
func (s *Registry) TestConnection(ctx context.Context, input ConnectionProbeInput) error {
	if _, err := PlatformIdentity(ctx); err != nil {
		return err
	}
	target, err := parseBaseURL(input.BaseURL)
	if err != nil {
		return err
	}
	target.Path += healthPath
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return domain.Problem("INVALID_INPUT", "base_url", "无法构造健康测试地址")
	}
	response, err := s.probe.Do(request)
	if err != nil {
		return domain.Problem("OPERATOR_UNREACHABLE", "base_url", "无法连接健康接口，请检查公网 DNS、HTTPS 证书和服务是否可达")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
		return domain.Problem("OPERATOR_UNREACHABLE", "base_url", "健康接口未返回 HTTP 200 或 204，请检查 Base URL 和 /healthz")
	}
	return nil
}

// newProbeClient 不使用代理、连接池或跳转，以便每次拨号都执行地址校验。
func newProbeClient() *http.Client {
	return &http.Client{
		Timeout: probeTimeout,
		Transport: &http.Transport{
			DialContext: dialPublicProbe, DisableKeepAlives: true,
			MaxResponseHeaderBytes: 16 << 10,
		},
		CheckRedirect: rejectProbeRedirect,
	}
}

// rejectProbeRedirect 让调用方只根据原健康接口的响应判断。
func rejectProbeRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// dialPublicProbe 检查全部解析结果，再按 IP 拨号，避免校验与连接之间二次解析。
func dialPublicProbe(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if err := validateProbeAddresses(addresses); err != nil {
		return nil, err
	}
	dialer := net.Dialer{}
	for _, ip := range addresses {
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return connection, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("无法连接健康接口")
}

// validateProbeAddresses 拒绝空解析和混合地址，避免回退时拨到内网。
func validateProbeAddresses(addresses []netip.Addr) error {
	if len(addresses) == 0 {
		return errors.New("健康接口无可用地址")
	}
	for _, ip := range addresses {
		if !isPublicProbeIP(ip) {
			return errors.New("健康接口解析到非公网地址")
		}
	}
	return nil
}

// isPublicProbeIP 排除私网、回环、链路本地、文档地址和 IPv6 转换网段。
func isPublicProbeIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !ipv6Public.Contains(ip)) {
		return false
	}
	for _, prefix := range reservedProbeNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// DatasetInvokeURL 固定普通 API 算子的执行路径，不读取响应中提供的地址。
func DatasetInvokeURL(baseURL string) (string, error) {
	target, err := parseBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	target.Path += "/invoke"
	return target.String(), nil
}

// NewPublicOperatorClient 为受限的普通算子调用复用健康探测的公网传输。
func NewPublicOperatorClient() *http.Client {
	client := newProbeClient()
	client.Timeout = 60 * time.Second
	return client
}
