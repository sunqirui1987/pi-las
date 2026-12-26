// 本文件处理官方 S3 端点、对象下载签名及与原生快照的内容核对。
package kodo

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/smithy-go/encoding/httpbinding"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// s3Endpoint 描述七牛 S3 兼容下载地址的区域和寻址方式。
type s3Endpoint struct {
	region string
	bucket string
}

// downloadEndpoint 校验下载原点；普通域名返回零值。S3 专用地址不得回退到原生签名。
func (c Connection) downloadEndpoint() (s3Endpoint, error) {
	if !httpsOrigin(c.DownloadOrigin) {
		return s3Endpoint{}, domain.Problem("INVALID_INPUT", "download_origin", "请输入 HTTPS 下载地址，不含路径或参数")
	}
	parsed, _ := url.Parse(c.DownloadOrigin)
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	name, ok := strings.CutSuffix(host, ".qiniucloud.net")
	if ok && isS3Host(name) {
		return s3Endpoint{}, invalidS3Endpoint()
	}
	name, ok = strings.CutSuffix(host, ".qiniucs.com")
	if !ok || !isS3Host(name) {
		return s3Endpoint{}, nil
	}
	labels := strings.Split(name, ".")
	region := labels[len(labels)-1]
	if parsed.Host != host || !validS3Region(region) || len(labels) > 3 || (len(labels) == 3 && labels[0] == "") {
		return s3Endpoint{}, invalidS3Endpoint()
	}
	var bucket string
	if len(labels) == 3 {
		bucket = labels[0]
	}
	if bucket != "" && bucket != c.Bucket {
		return s3Endpoint{}, domain.Problem("INVALID_INPUT", "download_origin", "S3 下载地址中的空间必须与配置空间一致")
	}
	return s3Endpoint{region: region, bucket: bucket}, nil
}

// isS3Host 根据区域标签识别七牛域名中的 S3 寻址形式。
func isS3Host(name string) bool {
	labels := strings.Split(name, ".")
	return len(labels) >= 2 && labels[len(labels)-2] == "s3"
}

// invalidS3Endpoint 提示应使用七牛官方可访问域名，而不是专用 CNAME 或非标准端口。
func invalidS3Endpoint() error {
	return domain.Problem("INVALID_INPUT", "download_origin", "请填写七牛官方 qiniucs.com S3 区域端点，不含端口")
}

// request 构造后端专用的 SigV4 下载请求；实际发送路径与签名保持同一套转义。
func (e s3Endpoint) request(ctx context.Context, grant Connection, key, method string) (*http.Request, error) {
	const emptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	path := "/" + key
	if e.bucket == "" {
		path = "/" + grant.Bucket + path
	}
	address := grant.DownloadOrigin + httpbinding.EscapePath(path, false)
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("X-Amz-Content-Sha256", emptyPayloadHash)
	credentials := aws.Credentials{AccessKeyID: grant.AccessKey, SecretAccessKey: grant.SecretKey}
	signer := v4.NewSigner(func(options *v4.SignerOptions) {
		options.DisableURIPathEscaping = true
	})
	if err := signer.SignHTTP(ctx, credentials, req, emptyPayloadHash, "s3", e.region, time.Now()); err != nil {
		return nil, err
	}
	return req, nil
}

// verifyS3Content 对 V1 核对正文；V2 只能接受七牛显式返回的同一指纹，不采用 S3 的其他 ETag。
func verifyS3Content(response *http.Response, object Object, body []byte) error {
	if kodoContentETag(body) == object.Hash {
		return nil
	}
	if fingerprint, err := base64.URLEncoding.DecodeString(object.Hash); err == nil &&
		len(fingerprint) == 1+sha1.Size && fingerprint[0] == 0x9e && matchesNativeETag(response.Header.Get("ETag"), object.Hash) {
		return nil
	}
	return revisionChanged()
}

// kodoContentETag 计算七牛公开的 QETag V1 内容校验值；V2 需要原上传分块信息，不能从正文推断。
func kodoContentETag(body []byte) string {
	const blockSize = 4 << 20
	var fingerprint [1 + sha1.Size]byte
	if len(body) <= blockSize {
		fingerprint[0] = 0x16
		sum := sha1.Sum(body)
		copy(fingerprint[1:], sum[:])
	} else {
		fingerprint[0] = 0x96
		blocks := sha1.New()
		for len(body) > 0 {
			size := min(len(body), blockSize)
			sum := sha1.Sum(body[:size])
			blocks.Write(sum[:])
			body = body[size:]
		}
		copy(fingerprint[1:], blocks.Sum(nil))
	}
	return base64.URLEncoding.EncodeToString(fingerprint[:])
}

// validS3Region 限定官方支持的 S3 区域，避免把未知地址送入签名链路。
func validS3Region(region string) bool {
	switch region {
	case "cn-east-1", "cn-east-2", "cn-north-1", "cn-south-1", "us-north-1", "ap-southeast-1", "ap-southeast-2", "ap-southeast-3":
		return true
	default:
		return false
	}
}
