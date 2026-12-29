// 本文件检查可交给模型的公网视频链接；网关不抓取用户提供的视频。
package modelconnection

import (
	"context"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// VideoResolver 只解析视频域名，不访问视频内容或重定向目标。
type VideoResolver interface {
	// LookupNetIP 返回该域名全部 IPv4 和 IPv6 地址。
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// videoHostname 接受标准完整域名（国际域名用 Punycode），拒绝短名和数字式 IP 别名。
var videoHostname = regexp.MustCompile("^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?[.])+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$")

// MediaHost 只做本地检查，原始链接和签名参数不改写、不进入错误。
func MediaHost(value string, allowHTTP bool) (string, error) {
	protocol := "HTTPS"
	if allowHTTP {
		protocol = "HTTP 或 HTTPS"
	}
	invalid := domain.Problem("INVALID_INPUT", "video_url", "请填写可公开访问的 "+protocol+" 直链，不含用户名、密码或片段")
	target, err := url.Parse(value)
	if err != nil || (target.Scheme != "https" && !(allowHTTP && target.Scheme == "http")) || target.User != nil || strings.ContainsAny(value, "#\\") {
		return "", invalid
	}
	port := "443"
	if target.Scheme == "http" {
		port = "80"
	}
	if strings.HasSuffix(target.Host, ":") || (target.Port() != "" && target.Port() != port) {
		return "", invalid
	}
	host := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if !IsPublicIP(ip) {
			return "", deniedVideoSource()
		}
		return host, nil
	}
	if len(host) > 253 || !videoHostname.MatchString(host) {
		return "", invalid
	}
	return host, nil
}

// deniedVideoSource 不返回域名解析出的任何地址。
func deniedVideoSource() error {
	return domain.Problem("NO_ALLOWED_ROUTE", "video_url", "视频地址必须指向公网，不能指向回环、私网或保留地址")
}

// CheckMedia 在派发前检查全部解析结果；模型服务仍须约束实际媒体抓取和跳转。
func CheckMedia(ctx context.Context, resolver VideoResolver, value string, allowHTTP bool) error {
	host, err := MediaHost(value, allowHTTP)
	if err != nil {
		return err
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	addresses, err := resolver.LookupNetIP(lookup, "ip", host+".")
	if err != nil || len(addresses) == 0 {
		return logging.Diagnose(domain.Problem("NO_ALLOWED_ROUTE", "video_url", "视频域名无法解析，请检查链接是否可从公网访问"), logging.Failure{
			Component: "operator", Operation: "resolve_video", Reason: "video_dns_unavailable",
		})
	}
	for _, ip := range addresses {
		if !IsPublicIP(ip) {
			return logging.Diagnose(deniedVideoSource(), logging.Failure{
				Component: "operator", Operation: "resolve_video", Reason: "video_non_public_address",
			})
		}
	}
	return nil
}
