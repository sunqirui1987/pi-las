// 本文件将下载连接错误映射为安全诊断；原始错误可能包含签名地址。
package kodo

import (
	"crypto/tls"
	"errors"
	"net"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// downloadConnectionError 区分证书、DNS 和连接超时，只返回固定文案及使用的字段。
func downloadConnectionError(operation string, s3 bool, cause error) error {
	field, label := downloadSetting(s3)
	var certificate *tls.CertificateVerificationError
	var dns *net.DNSError
	var network net.Error
	var detail string
	switch {
	case errors.As(cause, &certificate):
		detail = "HTTPS 证书校验失败，请检查「" + label + "」和证书"
		if !s3 {
			detail += "。也可清空下载域名，改用该空间的七牛官方 S3 区域端点"
		}
	case errors.As(cause, &dns):
		detail = "无法解析" + label + "，请检查存储配置和网关的 DNS"
	case errors.As(cause, &network) && network.Timeout():
		detail = "连接超时，请检查网关能否访问所配置的" + label
	default:
		detail = "未能建立下载连接，请检查网关能否访问所配置的" + label
	}
	return domain.Problem("STORAGE_UNAVAILABLE", field, "存储读取失败："+operation+"（"+detail+"）")
}

// downloadRouteError 提示实际读取路径缺少有效配置，不暴露原点或签名信息。
func downloadRouteError(operation string, s3 bool) error {
	field, label := downloadSetting(s3)
	return domain.Problem("STORAGE_UNAVAILABLE", field, "存储读取失败："+operation+"（请检查存储配置中的"+label+"）")
}

// downloadSetting 返回所用协议对应的表单字段和界面名称。
func downloadSetting(s3 bool) (string, string) {
	if s3 {
		return "s3_endpoint", "S3 区域端点"
	}
	return "download_domain", "下载域名"
}
