// 本文件验证验收客户端在回执不完整、中断和授权缺失时拒绝误报成功。
package acceptance

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestTaskFailure 不重发未知结果，也不在终端打印上游错误详情。
func TestTaskFailure(t *testing.T) {
	var submits, polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/operators/submit":
			submits.Add(1)
			if r.Header.Get("Idempotency-Key") == "" {
				t.Error("提交缺少幂等键")
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"metadata":{"task_id":"task_fixture","task_status":"PENDING","business_code":"0"}}`)
		case "/internal/operators/poll":
			if polls.Add(1) == 1 {
				io.WriteString(w, `{"metadata":{"task_id":"task_fixture","task_status":"RUNNING","business_code":"0"}}`)
				return
			}
			io.WriteString(w, `{"metadata":{"task_id":"task_fixture","task_status":"FAILED","business_code":"MODEL_RESULT_UNKNOWN","error_msg":"private-fixture"}}`)
		default:
			t.Error("未知验收请求")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	var logs bytes.Buffer
	s := suite{
		cfg:      Config{Gateway: server.URL, Origin: server.URL},
		http:     server.Client(),
		log:      &logs,
		interval: time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s.record(s.task(ctx, operatortask.TaskSubmit{
		TaskRef:         operatortask.TaskRef{OperatorID: actions},
		Data:            []byte(`{}`),
		ConfirmExternal: true,
	}))
	if submits.Load() != 1 || polls.Load() != 2 || s.failed != 1 || !strings.Contains(logs.String(), "MODEL_RESULT_UNKNOWN") || strings.Contains(logs.String(), "private-fixture") {
		t.Fatal("失败回执未按原编号查询、记录或脱敏")
	}
	cancel()
	if !errors.Is(s.wait(ctx), context.Canceled) {
		t.Fatal("取消后仍在轮询")
	}
}

// TestAcceptanceGuard 拒绝未批准的外发、不安全的管理地址以及含签名的共享画布输入。
func TestAcceptanceGuard(t *testing.T) {
	cfg := Config{
		Gateway:   "http://127.0.0.1:8080",
		Origin:    "http://localhost:3000",
		Email:     "acceptance@example.test",
		Password:  "fixture-only",
		Video:     "https://video.example.test/clip.mp4",
		DatasetID: "ds_fixture",
		Result:    Bucket{Bucket: "result", Prefix: "acceptance/"},
	}
	if _, err := newSuite(cfg, nil, io.Discard); err == nil {
		t.Fatal("缺少外发确认仍然登录")
	}
	cfg.Confirm = true
	if _, err := newSuite(cfg, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfg.QualityVideo = cfg.Video + "?signature=private"
	if _, err := newSuite(cfg, nil, io.Discard); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("未拒绝和隔离签名参数")
	}
	cfg.QualityVideo = ""
	cfg.Gateway = "http://example.test"
	if _, err := newSuite(cfg, nil, io.Discard); err == nil {
		t.Fatal("允许向非回环 HTTP 发送管理凭证")
	}
}

// TestSummaryContract 区分有效的空结果、缺失字段和错误嵌套。
func TestSummaryContract(t *testing.T) {
	if !validSummary(objects, `{"objects":[]}`) || !validSummary(sop, `{"segments":[]}`) {
		t.Fatal("没有匹配项仍是合法结果")
	}
	if validSummary(actions, `{"segments":[]}`) || validSummary(objects, `{"objects":null}`) || validOutput(sop, []byte(`{"final_summary":"{}"}`)) {
		t.Fatal("不完整回执未被发现")
	}
}
