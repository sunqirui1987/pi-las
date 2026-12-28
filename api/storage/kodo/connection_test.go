// 本文件验证存储连接分别校验 S3 端点和原生下载域名。
package kodo

import (
	"errors"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestValidateDownloadSettings 验证两个字段各自的格式、空间约束和至少配置一项的要求。
func TestValidateDownloadSettings(t *testing.T) {
	const endpoint = "https://s3.cn-east-1.qiniucs.com"
	const downloadDomain = "https://download.example.test"
	cases := []struct {
		name     string
		endpoint string
		domain   string
		field    string
	}{
		{name: "区域端点", endpoint: endpoint},
		{name: "空间端点", endpoint: "https://samples.s3.cn-south-1.qiniucs.com"},
		{name: "绑定域名", domain: downloadDomain},
		{name: "七牛绑定域名", domain: "https://samples.qiniucs.com"},
		{name: "同时配置", endpoint: endpoint, domain: downloadDomain},
		{name: "HTTP 下载域名与 HTTPS 端点", endpoint: endpoint, domain: "http://samples.hn-bkt.clouddn.com"},
		{name: "非 HTTP 协议", domain: "ftp://download.example.test", field: "download_domain"},
		{name: "HTTP 下载域名带参数", domain: "http://download.example.test?x=1", field: "download_domain"},
		{name: "HTTP 下载域名带凭证", domain: "http://user@download.example.test", field: "download_domain"},
		{name: "HTTP S3 端点", endpoint: "http://s3.cn-east-1.qiniucs.com", field: "s3_endpoint"},
		{name: "HTTP 空间端点填入下载域名", domain: "http://samples.s3.cn-east-1.qiniucs.com", field: "download_domain"},
		{name: "两项为空", field: "s3_endpoint"},
		{name: "混入绑定域名", endpoint: downloadDomain, field: "s3_endpoint"},
		{name: "混入官方端点", domain: endpoint, field: "download_domain"},
		{name: "非官方端点", domain: "https://samples.s3.cn-south-1.qiniucloud.net", field: "download_domain"},
		{name: "下载域名带路径", domain: downloadDomain + "/input/", field: "download_domain"},
		{name: "端点带路径", endpoint: endpoint + "/input/", field: "s3_endpoint"},
		{name: "端点带端口", endpoint: endpoint + ":443", field: "s3_endpoint"},
		{name: "未知区域", endpoint: "https://s3.invalid.qiniucs.com", field: "s3_endpoint"},
		{name: "空空间端点", endpoint: "https://.s3.cn-south-1.qiniucs.com", field: "s3_endpoint"},
		{name: "非规范端点", endpoint: "https://samples.S3.cn-south-1.QINIUCS.COM.", field: "s3_endpoint"},
		{name: "两项都填时仍校验端点", endpoint: "https://other.s3.cn-south-1.qiniucs.com", domain: downloadDomain, field: "s3_endpoint"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			connection := Connection{
				WorkspaceID: "workspace", Location: storage.Location{ConnectionID: "conn", Bucket: "samples", Prefix: "input/"},
				Purpose:    storage.Recording,
				S3Endpoint: test.endpoint, DownloadDomain: test.domain, AccessKey: "fake-ak", SecretKey: "fake-sk",
			}
			err := connection.ValidateLocation()
			if test.field == "" && err == nil {
				return
			}
			var problem *domain.Error
			if !errors.As(err, &problem) || problem.Code != "INVALID_INPUT" || problem.Field != test.field {
				t.Fatalf("下载配置校验结果不符: %v", err)
			}
		})
	}
}
