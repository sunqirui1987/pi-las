// 本文件用本地 TLS 验证普通算子的实际数据集请求和回执；不改生产公网限制。
package httpdataset

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TestExecuteBindsResultToRequest 验证完整文件正文通过 HTTPS 传递，只接受属于本次调用的结果。
func TestExecuteBindsResultToRequest(t *testing.T) {
	var sent atomic.Int32
	var wrongReceipt atomic.Bool
	input := dataset.Bundle{Files: []dataset.BundleFile{
		{Path: "meta/info.json", Content: []byte(`{"codebase_version":"v3.0"}`)},
		{Path: "videos/camera/chunk-000/file-000.mp4", Content: []byte{0, 1, 127, 255}},
	}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		var request Invocation
		if r.Method != http.MethodPost || r.URL.Path != "/v1/invoke" || json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("算子应只收到固定路径上的 JSON 请求")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.RequestID != "request_current" || request.OperatorID != "api_current" || request.OperatorVersion != "1" ||
			request.Input.DatasetID != "ds_input" || request.Input.SnapshotID != "snap_frozen" || request.Input.EpisodeCount != 2 ||
			request.Input.Format != dataset.LeRobotV3 || len(request.Input.Files) != len(input.Files) {
			t.Error("请求必须包含精确版本及完整固定数据集")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for index, file := range request.Input.Files {
			if file.Path != input.Files[index].Path || !bytes.Equal(file.Content, input.Files[index].Content) {
				t.Error("算子收到的相对路径或正文改变")
			}
		}
		id := request.RequestID
		if wrongReceipt.Load() {
			id = "request_other"
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(Response{RequestID: id, Output: OutputDataset{Files: request.Input.Files}}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	// 只在测试里把固定域名连接到本地 TLS；请求仍经实际编码、发送和响应解析。
	httpClient := server.Client()
	transport := httpClient.Transport.(*http.Transport)
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, server.Listener.Addr().String())
	}
	transport.TLSClientConfig.ServerName = "example.com"
	client := &Client{http: httpClient}
	snapshot := dataset.Snapshot{ID: "snap_frozen", DatasetID: "ds_input", Members: make([]dataset.Sample, 2)}
	invocation := Invocation{
		RequestID: "request_current", OperatorID: "api_current", OperatorVersion: "1",
		Input: NewInputDataset(snapshot, input),
	}
	output, err := client.Execute(t.Context(), "https://operator.example.test/v1", invocation)
	if err != nil || len(output.Files) != len(input.Files) || !bytes.Equal(output.Files[1].Content, input.Files[1].Content) {
		t.Fatal("完整结果应按原字节读回", err)
	}
	wrongReceipt.Store(true)
	output, err = client.Execute(t.Context(), "https://operator.example.test/v1", invocation)
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "INVALID_OPERATOR_RESPONSE" || len(output.Files) != 0 || sent.Load() != 2 {
		t.Fatal("其他请求的回执必须拒绝，且不能重发或返回数据集", err)
	}
}
