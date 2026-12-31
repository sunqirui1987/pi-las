// 本文件用模拟七牛 HTTP 响应验证 S3 寻址、签名和快照读取边界，不访问真实存储。
package kodo

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// s3TestTransport 在原始请求离开进程前返回测试响应。
type s3TestTransport func(*http.Request) (*http.Response, error)

// RoundTrip 将请求交给测试断言，不修改签名使用的主机或路径。
func (transport s3TestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

// TestS3CertificateError 验证只配置 S3 端点时，证书诊断定位到端点字段。
func TestS3CertificateError(t *testing.T) {
	location := storage.Location{ConnectionID: "test", Bucket: "samples", Prefix: "raw/"}
	client := NewClient(fixtureGrant{Connection{
		WorkspaceID: "workspace", Location: location, S3Endpoint: "https://s3.cn-south-1.qiniucs.com",
		AccessKey: "fixture-ak", SecretKey: "fixture-sk",
	}})
	client.http.Transport = s3TestTransport(func(_ *http.Request) (*http.Response, error) {
		return nil, &tls.CertificateVerificationError{Err: errors.New("fixture certificate error")}
	})
	_, _, _, err := client.download(t.Context(), "workspace", location, storage.Object{Key: "raw/sample.mp4"}, http.MethodGet)
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "STORAGE_UNAVAILABLE" || problem.Field != "s3_endpoint" || !strings.Contains(problem.Message, "检查「S3 区域端点」") {
		t.Fatal("证书诊断应定位到实际使用的 S3 区域端点")
	}
}

// TestReadS3Object 验证两种寻址均按授权下载，正文和下载后修订必须与快照一致。
func TestReadS3Object(t *testing.T) {
	const objectPath = "/raw/%E6%A0%B7%E6%9C%AC%20%2B%25.json"
	const host = "s3.cn-south-1.qiniucs.com"
	cases := []struct {
		name     string
		host     string
		path     string
		changed  bool
		tampered bool
		redirect bool
		wantCode string
	}{
		{name: "virtual host", host: "samples." + host, path: objectPath},
		{name: "path style", host: host, path: "/samples" + objectPath},
		{name: "bucket ending in s3", host: "sample-s3." + host, path: objectPath},
		{name: "replaced after download", host: host, path: "/samples" + objectPath, changed: true, wantCode: "INPUT_REVISION_CHANGED"},
		{name: "wrong bytes with matching header", host: host, path: "/samples" + objectPath, tampered: true, wantCode: "INPUT_REVISION_CHANGED"},
		{name: "redirect refused", host: host, path: "/samples" + objectPath, redirect: true, wantCode: "STORAGE_UNAVAILABLE"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			bucket := "samples"
			if test.host == "sample-s3."+host {
				bucket = "sample-s3"
			}
			location := storage.Location{ConnectionID: "test", Bucket: bucket, Prefix: "raw/"}
			object := storage.Object{Key: "raw/样本 +%.json", Hash: "FpLiADEaVoALPkdb8tJEJyRTXoe_", Size: 4, PutTime: 10}
			grant := Connection{
				WorkspaceID: "workspace", Location: location,
				StatOrigin: "https://rs.example.test", S3Endpoint: "https://" + test.host,
				AccessKey: "fixture-ak", SecretKey: "fixture-sk",
			}
			client := NewClient(fixtureGrant{grant})
			var stats, downloads int
			client.http.Transport = s3TestTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Host {
				case "rs.example.test":
					stats++
					entry := base64.URLEncoding.EncodeToString([]byte(bucket + ":" + object.Key))
					if r.URL.Path != "/stat/"+entry || !strings.HasPrefix(r.Header.Get("Authorization"), "Qiniu fixture-ak:") {
						t.Fatal("S3 下载不应改变原生快照查验")
					}
					current := object
					if stats == 2 && test.changed {
						current.PutTime++
					}
					encoded, err := json.Marshal(objectMetadata(current))
					if err != nil {
						t.Fatal(err)
					}
					return s3TestResponse(http.StatusOK, string(encoded)), nil
				case test.host:
					downloads++
					assertS3Request(t, r, test.path)
					if test.redirect {
						response := s3TestResponse(http.StatusTemporaryRedirect, "")
						response.Header.Set("Location", "https://redirect.example.test/")
						return response, nil
					}
					if test.tampered {
						response := s3TestResponse(http.StatusOK, "exxx")
						response.Header.Set("ETag", strconv.Quote(object.Hash))
						return response, nil
					}
					response := s3TestResponse(http.StatusOK, "etag")
					response.Header.Set("ETag", `"a-distinct-s3-etag"`)
					return response, nil
				default:
					t.Fatal("不得连接未授权地址或跟随跳转")
					return nil, nil
				}
			})
			_, err := client.ReadSmall(t.Context(), "other", location, object, 1024)
			requireCode(t, err, "NO_ALLOWED_ROUTE")
			if stats != 0 || downloads != 0 {
				t.Fatal("越权读取不得发起管理或下载请求")
			}
			body, err := client.ReadSmall(t.Context(), grant.WorkspaceID, location, object, 1024)
			if test.wantCode != "" {
				requireCode(t, err, test.wantCode)
				if len(body) != 0 {
					t.Fatal("失败时不得交付正文")
				}
			} else if err != nil || string(body) != "etag" || stats != 2 {
				t.Fatalf("未能在前后查验后读取对象: %v", err)
			}
			if downloads != 1 {
				t.Fatal("每次读取只应发起一次下载请求")
			}
			// 解码器提前结束时，读取器仍须核对剩余内容、长度和管理侧修订。
			stats = 0
			err = client.ReadStream(t.Context(), grant.WorkspaceID, location, object, 1024, func(reader io.Reader) error {
				var first [1]byte
				_, err := io.ReadFull(reader, first[:])
				return err
			})
			if test.wantCode != "" {
				requireCode(t, err, test.wantCode)
			} else if err != nil || stats != 2 {
				t.Fatal("提前退出未完成流式校验", err)
			}
			if downloads != 2 {
				t.Fatal("流式读取不应重复下载")
			}
		})
	}
}

// assertS3Request 验证实际发送的转义路径和 SigV4 范围，且没有原生令牌或条件头。
func assertS3Request(t *testing.T, r *http.Request, path string) {
	t.Helper()
	if r.Method != http.MethodGet || r.URL.EscapedPath() != path || r.URL.RawQuery != "" || r.Header.Get("If-Match") != "" {
		t.Fatal("S3 读取未按独立签名协议发出")
	}
	auth := r.Header.Get("Authorization")
	date := r.Header.Get("X-Amz-Date")
	if len(date) != 16 || !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=fixture-ak/"+date[:8]+"/cn-south-1/s3/aws4_request,") ||
		!strings.Contains(auth, "x-amz-content-sha256") || r.Header.Get("X-Amz-Content-Sha256") == "" || !strings.Contains(auth, "Signature=") {
		t.Fatal("缺少包含正确七牛区域和负载摘要的 SigV4 签名")
	}
}

// s3TestResponse 模拟可关闭的响应体，不携带真实密钥。
func s3TestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

// TestKodoContentETag 使用七牛 Rust SDK 公开示例验证单块和多块 V1 内容指纹。
func TestKodoContentETag(t *testing.T) {
	if kodoContentETag([]byte("etag")) != "FpLiADEaVoALPkdb8tJEJyRTXoe_" {
		t.Fatal("单块指纹与七牛示例不一致")
	}
	block := bytes.Repeat([]byte{'b'}, 4096)
	block[0] = 'A'
	block[4094] = '\r'
	block[4095] = '\n'
	body := bytes.Repeat(block, (9<<20)/len(block))
	if kodoContentETag(body) != "ljgVjMtyMsOgIySv79U8Qz4TrUO4" {
		t.Fatal("多块指纹与七牛示例不一致")
	}
}

// TestVerifyS3V2Fingerprint 要求分块上传对象的 S3 响应明确返回相同的原生指纹。
func TestVerifyS3V2Fingerprint(t *testing.T) {
	const fingerprint = "ns56DcSIfBFUENXjdhsJTIvl3Rcu"
	object := storage.Object{Hash: fingerprint}
	response := &http.Response{Header: make(http.Header)}
	response.Header.Set("ETag", `"s3-multipart-etag"`)
	body := []byte("helloworld")
	requireCode(t, verifyS3Content(response, object, kodoContentETag(body)), "INPUT_REVISION_CHANGED")
	response.Header.Set("ETag", strconv.Quote(fingerprint))
	if err := verifyS3Content(response, object, kodoContentETag(body)); err != nil {
		t.Fatal("不应拒绝相同的服务端 V2 指纹", err)
	}
}

// kodoContentETag 用不与分块边界对齐的缓冲区验证单块和多块指纹。
func kodoContentETag(body []byte) string {
	digest := newContentDigest()
	for len(body) > 0 {
		n := min(len(body), 65537)
		if _, err := digest.Write(body[:n]); err != nil {
			return ""
		}
		body = body[n:]
	}
	return digest.finish()
}
