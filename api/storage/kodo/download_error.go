// 本文件将下载和管理失败映射为安全诊断；原始错误可能包含签名地址。
package kodo

import (
	"context"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// storageFailure 只使用已通过授权的连接编号，永远不记录空间、路径或地址。
func storageFailure(grant Connection, operation, route, reason string, status int) logging.Failure {
	return logging.Failure{
		Component: "kodo", Operation: operation, Route: route, Reason: reason,
		ConnectionID: grant.ConnectionID, UpstreamStatus: status,
	}
}

// downloadConnectionError 区分证书、DNS 和超时，并提示当前实际使用的配置项。
func downloadConnectionError(grant Connection, operation, route string, cause error) error {
	field, label := downloadSetting(route)
	reason := logging.NetworkReason(cause)
	var detail string
	switch reason {
	case "canceled":
		return logging.Diagnose(context.Canceled, storageFailure(grant, operation, route, reason, 0))
	case "tls_certificate":
		detail = "HTTPS 证书校验失败，请检查「" + label + "」和证书"
		if route != "s3" {
			detail += "。也可清空下载域名，改用该空间的七牛官方 S3 区域端点"
		}
	case "dns":
		detail = "无法解析" + label + "，请检查存储配置和网关的 DNS"
	case "timeout":
		detail = "连接超时，请检查网关能否访问所配置的" + label
	default:
		detail = "未能建立下载连接，请检查网关能否访问所配置的" + label
	}
	problem := domain.Problem("STORAGE_UNAVAILABLE", field, "存储读取失败："+operation+"（"+detail+"）")
	return logging.Diagnose(problem, storageFailure(grant, operation, route, reason, 0))
}

// downloadRouteError 提示实际读取路径缺少有效配置，不暴露原点或签名信息。
func downloadRouteError(grant Connection, operation, route, reason string) error {
	field, label := downloadSetting(route)
	problem := domain.Problem("STORAGE_UNAVAILABLE", field, "存储读取失败："+operation+"（请检查存储配置中的"+label+"）")
	return logging.Diagnose(problem, storageFailure(grant, operation, route, reason, 0))
}

// downloadSetting 返回所用协议对应的表单字段和界面名称。
func downloadSetting(route string) (string, string) {
	if route == "s3" {
		return "s3_endpoint", "S3 区域端点"
	}
	return "download_domain", "下载域名"
}

// downloadRoute 标记已选的下载方式及协议，不输出原点，也不尝试替代路由。
func downloadRoute(grant Connection) string {
	switch {
	case grant.DownloadDomain == "":
		return "s3"
	case httpsOrigin(grant.DownloadDomain):
		return "native_https"
	case matchesOrigin(grant.DownloadDomain, "http"):
		return "native_http"
	default:
		return "native"
	}
}

// storageReadError 只保留固定操作名、分类和 HTTP 状态，隐藏上游正文。
func storageReadError(grant Connection, operation, route, reason string, status int) error {
	failure := storageFailure(grant, operation, route, reason, status)
	if reason == "canceled" {
		return logging.Diagnose(context.Canceled, failure)
	}
	message := "存储读取失败：" + operation
	if status > 0 && status != 200 {
		message += fmt.Sprintf("（HTTP %d）", status)
	}
	return logging.Diagnose(domain.Problem("STORAGE_UNAVAILABLE", "location", message), failure)
}

// responseReadReason 将解析错误与明确的传输异常分开，不记录上游正文。
func responseReadReason(err error) string {
	reason := logging.NetworkReason(err)
	if reason == "connection_error" {
		return "invalid_response"
	}
	return reason
}
