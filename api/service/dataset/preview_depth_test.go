// 深度预览只能读取 LAS 的单个可视化视频，错误不能带出临时地址。
package dataset

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

type depthTransport func(*http.Request) (*http.Response, error)

func (send depthTransport) RoundTrip(r *http.Request) (*http.Response, error) { return send(r) }

func TestDepthVideo(t *testing.T) {
	const host = "las-ai-cn-beijing-online.tos-cn-beijing.volces.com"
	const address = "https://" + host + "/visual.mp4?signature=private"
	const mp4 = "0000ftypisom0000"
	const item = `{"name":"file-000_depth_visualization.mp4","url":"` + address + `"}`
	const valid = `{"artifacts":[{"name":"part.npz"},` + item + `]}`
	for _, tc := range []struct {
		name, output, body string
		status             int
		length             int64
		valid              bool
	}{
		{"mp4", valid, mp4, 200, int64(len(mp4)), true},
		{"missing", `{"artifacts":[]}`, "", 0, 0, false},
		{"ambiguous", `{"artifacts":[` + item + "," + item + `]}`, "", 0, 0, false},
		{"untrusted", strings.Replace(valid, host, "example.org", 1), "", 0, 0, false},
		{"insecure", strings.Replace(valid, "https:", "http:", 1), "", 0, 0, false},
		{"redirect", valid, "", 302, 0, false},
		{"expired", valid, "", 403, 0, false},
		{"html", valid, "<html>invalid</html>", 200, -1, false},
		{"too_large", valid, mp4, 200, maxVideoBytes + 1, false},
		{"truncated", valid, mp4, 200, 1024, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := modelconnection.NewHTTPClient()
			client.Transport = depthTransport(func(r *http.Request) (*http.Response, error) {
				if tc.status == 0 || r.URL.String() != address || r.Method != "GET" {
					t.Fatal("不应访问该地址")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), ContentLength: tc.length, Header: http.Header{"Location": {"https://example.org/"}}}, nil
			})
			b, err := depthVideo(t.Context(), client, []byte(tc.output))
			if tc.valid {
				if err != nil || string(b) != mp4 {
					t.Fatal("无法读取可视化 MP4")
				}
			} else if err == nil || len(b) != 0 || strings.Contains(err.Error(), "private") {
				t.Fatal("未拒绝无效回执或泄露了私有内容")
			}
		})
	}
}

func TestPreviewDepthRequiresMember(t *testing.T) {
	s := NewDatasetService(nil, nil, nil, nil)
	if _, err := s.PreviewDepth(t.Context(), "result", 0, "revision", "run/node/field"); err == nil {
		t.Fatal("未认证用户不能读取深度")
	}
}
