// 验证原生视频控件需要的范围请求和当前步骤定位参数。
package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

type depthService struct {
	datasetConsole
	calls int
}

func (s *depthService) PreviewDepth(_ context.Context, id string, episode int, revision, annotation string) ([]byte, error) {
	s.calls++
	if id != "result" || episode != 1 || revision != strings.Repeat("a", 64) || annotation != "run/node/field" {
		return nil, nil
	}
	return []byte("0000ftypisom0000"), nil
}

func TestDepthRange(t *testing.T) {
	s := &depthService{}
	h := NewDatasetHandler(s, nil)
	path := "/preview/depth?episode=1&annotation=run%2Fnode%2Ffield&input_revision=" + strings.Repeat("a", 64)
	for _, extra := range []string{"", "&episode=1", "&url=untrusted", "&annotation=another"} {
		r := httptest.NewRequest("GET", path+extra, nil)
		r.SetPathValue("dataset_id", "result")
		r.Header.Set("Range", "bytes=4-7")
		w := httptest.NewRecorder()
		h.PreviewDepth(w, r)
		if extra != "" {
			if w.Code != 400 {
				t.Errorf("歧义请求应拒绝，得到 %d", w.Code)
			}
			continue
		}
		if w.Code != 206 || w.Body.String() != "ftyp" || w.Header().Get("Content-Type") != "video/mp4" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Fatal("范围响应或缓存策略错误")
		}
	}
	if s.calls != 1 {
		t.Fatal("无效参数不应到达业务层")
	}
}
