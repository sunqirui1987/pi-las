// 本文件验证连接登记在访问云端前区分原生与官方 S3 下载地址。
package kodo

import "testing"

// TestValidateLocationDownloadOrigin 区分七牛 S3 兼容端点和原生 HTTPS 下载域名。
func TestValidateLocationDownloadOrigin(t *testing.T) {
	cases := []struct {
		origin string
		valid  bool
	}{
		{origin: "https://samples.s3.cn-south-1.qiniucs.com", valid: true},
		{origin: "https://s3.cn-east-1.qiniucs.com", valid: true},
		{origin: "https://samples.S3.cn-south-1.QINIUCS.COM."},
		{origin: "https://.s3.cn-south-1.qiniucs.com"},
		{origin: "https://other.s3.cn-south-1.qiniucs.com"},
		{origin: "https://samples.s3.cn-south-1.qiniucs.com:443"},
		{origin: "https://samples.s3.cn-south-1.qiniucs.com/input/"},
		{origin: "https://samples.s3.invalid.qiniucs.com"},
		{origin: "https://samples.s3.cn-south-1.qiniucloud.net"},
		{origin: "https://download.example.test", valid: true},
		{origin: "https://samples.qiniucs.com", valid: true},
	}
	for _, test := range cases {
		t.Run(test.origin, func(t *testing.T) {
			connection := Connection{
				Project: "workspace", Location: Location{ConnectionID: "conn", Bucket: "samples", Prefix: "input/"},
				DownloadOrigin: test.origin, AccessKey: "fake-ak", SecretKey: "fake-sk",
			}
			if err := connection.ValidateLocation(); (err == nil) != test.valid {
				t.Fatalf("下载域名校验结果不符: %v", err)
			}
		})
	}
}
