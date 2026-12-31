// 本文件用显式模拟的七牛管理响应验证录制播放签名和脱敏，不读取视频正文。
package kodo

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/storage"
)

// TestPlaybackURL 检查原生与 S3 的限时单对象签名、对象修订和授权范围。
func TestPlaybackURL(t *testing.T) {
	location := storage.Location{ConnectionID: "recording", Bucket: "samples", Prefix: "raw/测试 +/"}
	object := storage.Object{
		Key:     location.Prefix + "videos/front/chunk-000/file-000.mp4",
		Hash:    "fixture-hash",
		PutTime: 1,
		Size:    100,
	}
	grant := Connection{
		WorkspaceID: "workspace",
		Location:    location,
		Purpose:     storage.Recording,
		StatOrigin:  "https://stat.example.com",
		S3Endpoint:  "https://s3.cn-east-1.qiniucs.com",
		AccessKey:   "fixture-private-ak",
		SecretKey:   "fixture-private-sk",
	}
	// S3 访问域名应按本空间寻址，地址栏中已保存的区域端点不应覆盖访问域名。
	for _, scheme := range []string{"http", "https"} {
		grant.DownloadDomain = scheme + "://samples.s3.cn-south-1.qiniucs.com"
		client := NewClient(fixtureGrant{grant})
		client.http.Transport = s3TestTransport(func(request *http.Request) (*http.Response, error) {
			if request.URL.Host != "stat.example.com" {
				t.Fatal("签发 S3 直链不应读取视频正文")
			}
			return s3TestResponse(200, `{"fsize":100,"putTime":1,"hash":"fixture-hash"}`), nil
		})
		address, _, err := client.PlaybackURL(t.Context(), "workspace", location, object)
		parsed, parseErr := url.Parse(address)
		if err != nil || parseErr != nil || !strings.HasPrefix(address, grant.DownloadDomain+"/") ||
			parsed.Path != "/"+object.Key || parsed.Query().Get("X-Amz-Signature") == "" ||
			!strings.Contains(parsed.Query().Get("X-Amz-Credential"), "/cn-south-1/") || parsed.Query().Has("token") {
			t.Fatal("七牛 S3 下载地址应保留域名和协议，并按实际区域签名")
		}
	}
	for _, origin := range []string{"", "https://cdn.example.com", "http://cdn.example.com"} {
		grant.DownloadDomain = origin
		client := NewClient(fixtureGrant{grant})
		client.http.Transport = s3TestTransport(func(request *http.Request) (*http.Response, error) {
			if request.URL.Host != "stat.example.com" || !strings.HasPrefix(request.URL.Path, "/stat/") {
				t.Fatal("直链签发不应下载视频")
			}
			return s3TestResponse(200, `{"fsize":100,"putTime":1,"hash":"fixture-hash"}`), nil
		})
		before := time.Now().Add(playbackTTL).Unix()
		address, expiry, err := client.PlaybackURL(t.Context(), "workspace", location, object)
		parsed, parseErr := url.Parse(address)
		if err != nil || parseErr != nil || expiry < before || expiry > time.Now().Add(playbackTTL).Unix() || strings.Contains(address, grant.SecretKey) {
			t.Fatal("临时地址签发失败或包含私钥")
		}
		params := parsed.Query()
		if origin == "" {
			if parsed.Path != "/samples/"+object.Key || params.Get("X-Amz-SignedHeaders") != "host" ||
				params.Get("X-Amz-Expires") != strconv.Itoa(int(playbackTTL.Seconds())) || params.Get("X-Amz-Signature") == "" {
				t.Fatal("S3 签名必须允许浏览器自行请求 Range")
			}
		} else if parsed.Path != "/"+object.Key || !strings.HasPrefix(address, origin+"/") ||
			params.Get("e") != strconv.FormatInt(expiry, 10) || params.Get("token") == "" {
			t.Fatal("原生签名未按配置的访问域名和协议生成")
		}
		if _, _, err := client.PlaybackURL(t.Context(), "other", location, object); err == nil {
			t.Fatal("不得借用其他工作台的授权")
		}
		changed := object
		changed.PutTime++
		if _, _, err := client.PlaybackURL(t.Context(), "workspace", location, changed); err == nil {
			t.Fatal("替换后的同名对象不能续签")
		}
		changed.Key = location.Prefix + "data/file-000.parquet"
		if _, _, err := client.PlaybackURL(t.Context(), "workspace", location, changed); err == nil {
			t.Fatal("不得签发非视频对象")
		}
		grant.DownloadDomain = "https://fixture-private-domain.example.com/path"
		client.grants = fixtureGrant{grant}
		_, _, err = client.PlaybackURL(t.Context(), "workspace", location, object)
		assertStorageFailureLog(t, err, "native", "invalid_configuration", 0, grant.DownloadDomain)
	}
}
