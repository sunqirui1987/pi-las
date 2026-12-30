// 本文件用内存 HTTP 响应区分 LAS 提交不确定、查询可恢复和终态拒绝。
package las

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// offlineLAS 记录外发次数和派发标记，只允许已声明的模拟响应。
type offlineLAS struct {
	status     int
	body       string
	calls      int
	dispatched bool
}

// Connection 在模拟撤权后禁止继续使用原连接。
func (stub *offlineLAS) Connection(_ context.Context, _ string, revision string) (Credentials, error) {
	if revision == "revoked" {
		return Credentials{}, Changed()
	}
	return Credentials{APIKey: "local-test-key"}, nil
}

// RoundTrip 提交前检查派发标记和请求头，不访问外部接口。
func (stub *offlineLAS) RoundTrip(req *http.Request) (*http.Response, error) {
	stub.calls++
	if req.Header.Get("Authorization") != "Bearer local-test-key" || strings.HasSuffix(req.URL.Path, "submit") && !stub.dispatched {
		return nil, errors.New("派发顺序错误")
	}
	if stub.status == 0 {
		return nil, io.EOF
	}
	return &http.Response{StatusCode: stub.status, Body: io.NopCloser(strings.NewReader(stub.body))}, nil
}

// TestLASRecovery 即使同为限流，提交和续查的恢复语义也不同。
func TestLASRecovery(t *testing.T) {
	stub := &offlineLAS{}
	client := NewClient(stub, &http.Client{Transport: stub}, nil)
	task := NewTask(client, Scenario{
		ID: "example",
		// Parse 提取样片地址交由客户端预检。
		Parse: func(raw json.RawMessage) (Sources, error) {
			var input struct {
				URL string `json:"url"`
			}
			if err := Decode(raw, &input); err != nil {
				return Sources{}, err
			}
			return Sources{Addresses: []string{input.URL}}, nil
		},
		// ValidResult 仅接受本次模拟任务的完整帧数。
		ValidResult: func(raw json.RawMessage) bool {
			return string(raw) == `{"frames":2}`
		},
	})
	ctx := t.Context()
	call := operator.TaskCall{Input: json.RawMessage(`{"url":"https://8.8.8.8/clip.mp4"}`)}
	if _, err := task.Submit(ctx, call); err == nil {
		t.Fatal("缺少派发检查点")
	}
	call.BeforeDispatch = func(context.Context) error {
		return context.Canceled
	}
	if _, err := task.Submit(ctx, call); !errors.Is(err, context.Canceled) {
		t.Fatal("应停止派发")
	}
	for _, input := range []string{`{}`, `{"url":"http://sample.test/movie.mp4"}`, `{"url":"test"}`, `{"unknown":"key"}`} {
		if _, err := task.Submit(ctx, operator.TaskCall{Input: []byte(input)}); err == nil {
			t.Error("未拒绝无效输入")
		}
	}
	call.ConnectionRevision = "revoked"
	if _, err := task.Submit(ctx, call); err == nil {
		t.Fatal("连接已撤销")
	}
	if stub.calls != 0 {
		t.Fatal("验证失败却发生外发")
	}
	call.ConnectionRevision = "current"
	call.BeforeDispatch = func(context.Context) error {
		stub.dispatched = true
		return nil
	}
	for _, status := range []int{429, 400, 403, 500, 0} {
		stub.status = status
		_, err := task.Submit(ctx, call)
		if err == nil || errors.Is(err, operator.ErrDispatchFinal) != (status >= 400 && status < 500) || errors.Is(err, operator.ErrPollRetry) {
			t.Errorf("提交错误分类不符 %d", status)
		}
	}
	poll := operator.PollCall{UpstreamID: "job-1"}
	for _, status := range []int{429, 503, 0} {
		stub.status = status
		if _, err := task.Poll(ctx, poll); !errors.Is(err, operator.ErrPollRetry) {
			t.Errorf("查询应可重试 %d", status)
		}
	}
	stub.status = 200
	for _, body := range []string{
		"invalid",
		`{}`,
		`{"metadata":{"business_code":"0","operator_id":"other"}}`,
		`{"metadata":{"business_code":"0","task_id":"wrong"}}`,
		`{"metadata":{"business_code":"Model.InputLimitExceeded"}}`,
	} {
		stub.body = body
		if _, err := task.Poll(ctx, poll); err == nil || errors.Is(err, operator.ErrPollRetry) {
			t.Error("接受无效回执", body)
		}
	}
	for _, state := range []string{
		"PENDING",
		"RUNNING",
		"TIMEOUT",
		"EXPIRED",
		"CANCELLED",
		"FAILED",
		"OTHER",
		"COMPLETED",
	} {
		stub.body = `{"metadata":{"business_code":"0","task_id":"job-1","task_status":"` + state + `"},"data":{"frames":2}}`
		result, err := task.Poll(ctx, poll)
		pending := state == "PENDING" || state == "RUNNING"
		if (err == nil) != (pending || state == "COMPLETED") || result.Pending != pending {
			t.Error(state, err)
		}
	}
	stub.body = `{"metadata":{"business_code":"0","task_id":"job-1","task_status":"COMPLETED"},"data":{"frames":0}}`
	if _, err := task.Poll(ctx, poll); err == nil {
		t.Fatal("无效的终态产物")
	}
	poll.ConnectionRevision = "revoked"
	if _, err := task.Poll(ctx, poll); err == nil {
		t.Fatal("撤权后仍可调用")
	}
	if _, err := task.Poll(ctx, operator.PollCall{}); err == nil {
		t.Fatal("缺少任务编号")
	}
}
