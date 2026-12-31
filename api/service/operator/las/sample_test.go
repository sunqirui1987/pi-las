// 本文件通过显式模拟的 LAS 传输验证公开样例派发、续查和日志边界。
package las_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
)

// sampleLAS 只响应一次提交和一次原编号查询。
type sampleLAS struct {
	t          *testing.T
	dispatched bool
	requests   int
	def        operator.TaskDefinition
}

// Connection 提供仅在内存传输中使用的测试凭证。
func (s *sampleLAS) Connection(context.Context, string, string) (las.Credentials, error) {
	return las.Credentials{APIKey: "fixture-api-key"}, nil
}

// RoundTrip 校验提交带有限时媒体，查询只带原编号。
func (s *sampleLAS) RoundTrip(req *http.Request) (*http.Response, error) {
	data, err := io.ReadAll(req.Body)
	if err != nil || !s.dispatched || !bytes.Contains(data, []byte(s.def.ID)) {
		s.t.Fatal("派发顺序或场景错误")
	}
	s.requests++
	response := `{"metadata":{"business_code":"0","task_id":"job-1","task_status":"ACCEPTED"}}`
	switch s.requests {
	case 1:
		if !strings.HasSuffix(req.URL.Path, "submit") || !bytes.Contains(data, []byte("fixture-signature")) {
			s.t.Fatal("未提交限时链接")
		}
	case 2:
		if !strings.HasSuffix(req.URL.Path, "poll") || bytes.Contains(data, []byte("fixture-signature")) || !bytes.Contains(data, []byte("job-1")) {
			s.t.Fatal("未按原任务号续查")
		}
		response = `{"metadata":{"business_code":"0","task_id":"job-1","task_status":"COMPLETED"},"data":` + string(s.def.ExampleOutput) + "}"
	default:
		s.t.Fatal("已受理后重复提交")
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
}

// TestSampleDispatch 确认模板不能由外部 JSON 冒充，签名和密钥不进入日志与受理回执。
func TestSampleDispatch(t *testing.T) {
	for _, def := range []operator.TaskDefinition{precheck.Definition(), depth.Definition()} {
		var logs bytes.Buffer
		ctx := logging.WithLogger(t.Context(), logging.New(&logs))
		stub := &sampleLAS{t: t, def: def}
		client := las.NewClient(stub, &http.Client{Transport: stub}, nil)
		task := precheck.NewTask(client)
		if def.ID == depth.ID {
			task = depth.NewTask(client)
		}
		if task.ValidateInput([]byte("{}")) == nil {
			t.Fatal("外部请求冒充了内部片段")
		}
		call := operator.TaskCall{
			Input:          []byte(`{"video_url":"https://8.8.8.8/other.mp4"}`),
			SampleVideoURL: "https://8.8.8.8/clip.mp4?token=fixture-signature",
			BeforeDispatch: func(context.Context) error {
				stub.dispatched = true
				return nil
			},
		}
		if _, err := task.Submit(ctx, call); err == nil || stub.dispatched {
			t.Fatal("不应允许替换模板的媒体")
		}
		call.Input = []byte("{}")
		receipt, err := task.Submit(ctx, call)
		if err != nil || receipt.UpstreamID != "job-1" || len(receipt.Output) != 0 || string(call.Input) != "{}" {
			t.Fatal("未取得独立的提交检查点", err)
		}
		result, err := task.Poll(ctx, operator.PollCall{UpstreamID: receipt.UpstreamID})
		if err != nil || result.Pending || len(result.Output) == 0 || stub.requests != 2 {
			t.Fatal("续查未完成", err)
		}
		if strings.Contains(logs.String(), "fixture-") || strings.Contains(logs.String(), "8.8.8.8") {
			t.Fatal("日志包含敏感内容")
		}
	}
}
