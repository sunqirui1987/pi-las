// 本文件处理官方 S3 端点、对象下载签名及与原生快照的内容核对。
package kodo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/smithy-go/encoding/httpbinding"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// s3Endpoint 描述七牛 S3 兼容下载地址的区域和寻址方式。
type s3Endpoint struct {
	region string
	bucket string
}

// parseS3Endpoint 校验官方 S3 地址和空间，拒绝把下载域名当成签名端点。
func (c Connection) parseS3Endpoint() (s3Endpoint, error) {
	if !httpsOrigin(c.S3Endpoint) {
		return s3Endpoint{}, invalidS3Endpoint()
	}
	parsed, _ := url.Parse(c.S3Endpoint)
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	name, ok := strings.CutSuffix(host, ".qiniucs.com")
	if !ok || !isS3Host(name) {
		return s3Endpoint{}, invalidS3Endpoint()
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
		return s3Endpoint{}, domain.Problem("INVALID_INPUT", "s3_endpoint", "S3 端点中的空间必须与配置空间一致")
	}
	return s3Endpoint{region: region, bucket: bucket}, nil
}

// IsQiniuS3Address 识别七牛 S3 形式，包含不允许使用的专用 CNAME 和非标准端口。
func IsQiniuS3Address(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	for _, suffix := range []string{".qiniucs.com", ".qiniucloud.net"} {
		if name, ok := strings.CutSuffix(host, suffix); ok && isS3Host(name) {
			return true
		}
	}
	return false
}

// isS3Host 根据区域标签识别七牛域名中的 S3 寻址形式。
func isS3Host(name string) bool {
	labels := strings.Split(name, ".")
	return len(labels) >= 2 && labels[len(labels)-2] == "s3"
}

// invalidS3Endpoint 提示应使用七牛官方可访问域名，而不是专用 CNAME 或非标准端口。
func invalidS3Endpoint() error {
	return domain.Problem("INVALID_INPUT", "s3_endpoint", "请填写七牛官方 HTTPS S3 区域端点，不含端口、路径或参数")
}

// request 构造后端专用的 SigV4 下载请求；实际发送路径与签名保持同一套转义。
func (e s3Endpoint) request(ctx context.Context, grant Connection, key, method string) (*http.Request, error) {
	return e.payloadRequest(ctx, grant, key, method, nil)
}

// payloadRequest 将写入的内容摘要和防覆盖条件一起签名，签名只允许发送到对应区域。
func (e s3Endpoint) payloadRequest(ctx context.Context, grant Connection, key, method string, data []byte) (*http.Request, error) {
	digest := sha256.Sum256(data)
	payloadHash := hex.EncodeToString(digest[:])
	address := e.objectAddress(grant, key)
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if method == http.MethodPut {
		req.Header.Set("If-None-Match", "*")
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	credentials := aws.Credentials{AccessKeyID: grant.AccessKey, SecretAccessKey: grant.SecretKey}
	signer := v4.NewSigner(func(options *v4.SignerOptions) {
		options.DisableURIPathEscaping = true
	})
	if err := signer.SignHTTP(ctx, credentials, req, payloadHash, "s3", e.region, time.Now()); err != nil {
		return nil, err
	}
	return req, nil
}

// verifyS3Content 对 V1 核对正文；V2 只能接受七牛显式返回的同一指纹，不采用 S3 的其他 ETag。
func verifyS3Content(response *http.Response, object storage.Object, digest string) error {
	if digest == object.Hash {
		return nil
	}
	if fingerprint, err := base64.URLEncoding.DecodeString(object.Hash); err == nil &&
		len(fingerprint) == 1+sha1.Size && fingerprint[0] == 0x9e && matchesNativeETag(response.Header.Get("ETag"), object.Hash) {
		return nil
	}
	return revisionChanged()
}

// contentDigest 对 S3 下载流按七牛 QETag V1 的四兆字节分块累计指纹，不缓存原件。
type contentDigest struct {
	block  hash.Hash
	blocks hash.Hash
	used   int
	size   int64
}

// newContentDigest 创建独立的分块校验器。
func newContentDigest() *contentDigest {
	return &contentDigest{block: sha1.New(), blocks: sha1.New()}
}

// Write 支持下载缓冲区与对象分块任意错位。恰好一块仍采用单块指纹。
func (d *contentDigest) Write(data []byte) (int, error) {
	const blockSize = 4 << 20
	n := len(data)
	d.size += int64(n)
	for len(data) > 0 {
		if d.used == blockSize {
			d.blocks.Write(d.block.Sum(nil))
			d.block.Reset()
			d.used = 0
		}
		step := min(blockSize-d.used, len(data))
		d.block.Write(data[:step])
		data = data[step:]
		d.used += step
	}
	return n, nil
}

// finish 在读完所有字节后结算一次，V2 仍按原上传修订与响应头校验。
func (d *contentDigest) finish() string {
	raw := d.block.Sum(nil)
	if d.size == int64(d.used) {
		return base64.URLEncoding.EncodeToString(append([]byte{0x16}, raw...))
	}
	d.blocks.Write(raw)
	return base64.URLEncoding.EncodeToString(d.blocks.Sum([]byte{0x96}))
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

// objectAddress 保持内部读取和临时读取地址的转义、寻址方式一致。
func (e s3Endpoint) objectAddress(grant Connection, key string) string {
	path := "/" + key
	if e.bucket == "" {
		path = "/" + grant.Bucket + path
	}
	return grant.S3Endpoint + httpbinding.EscapePath(path, false)
}

// presignTestMedia 签发只允许读取单个测试文件的 GET 请求，不要求浏览器另附请求头。
func (e s3Endpoint) presignTestMedia(ctx context.Context, grant Connection, key string, ttl time.Duration) (string, error) {
	address := e.objectAddress(grant, key) + "?X-Amz-Expires=" + strconv.Itoa(int(ttl.Seconds()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	credentials := aws.Credentials{AccessKeyID: grant.AccessKey, SecretAccessKey: grant.SecretKey}
	signer := v4.NewSigner(func(options *v4.SignerOptions) {
		options.DisableURIPathEscaping = true
	})
	signed, _, err := signer.PresignHTTP(ctx, credentials, req, "UNSIGNED-PAYLOAD", "s3", e.region, time.Now())
	return signed, err
}
