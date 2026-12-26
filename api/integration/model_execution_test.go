// 本文件用合成 LeRobot 录制验证正式模型运行的完整输入与原子结果；七牛和对象存储显式模拟。
package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelrun"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
	"github.com/sunqirui1987/pi-las/api/store"
)

// formalModelUpstream 为每条 Episode 提供不同会话、消息和已知终态，验证顺序和画面格式。
type formalModelUpstream struct {
	t       *testing.T
	labels  []string
	created int
	sent    int
	queried int
}

// CreateTest 核对新会话在上一条 Episode 回执结束后创建，并复用固定判定标准。
func (u *formalModelUpstream) CreateTest(_ context.Context, prompt string) (string, error) {
	if u.created != u.queried || u.created >= len(u.labels) || prompt != "检查机器人操作" {
		u.t.Fatal("每条 Episode 应按序使用该版本提示词创建独立会话")
	}
	u.created++
	return fmt.Sprintf("session_%d", u.created), nil
}

// SendEvidence 核对每个会话只收到一批可解码的实际视频派生画面。
func (u *formalModelUpstream) SendEvidence(_ context.Context, session string, frames [][]byte) (string, error) {
	u.sent++
	if u.sent != u.created || session != fmt.Sprintf("session_%d", u.sent) || len(frames) == 0 || len(frames) > 16 {
		u.t.Fatal("证据应独立发送到对应 Episode 的会话")
	}
	for _, frame := range frames {
		if _, err := jpeg.Decode(bytes.NewReader(frame)); err != nil {
			u.t.Fatal("模型证据不是有效 JPEG", err)
		}
	}
	return fmt.Sprintf("message_%d", u.sent), nil
}

// TestEvents 仅为已发送的原会话消息返回预设标签。
func (u *formalModelUpstream) TestEvents(_ context.Context, session, message string) (string, bool, error) {
	u.queried++
	if u.sent != u.queried || session != fmt.Sprintf("session_%d", u.queried) || message != fmt.Sprintf("message_%d", u.queried) {
		u.t.Fatal("正式调用只能查询原会话和消息")
	}
	return u.labels[u.queried-1], true, nil
}

// TestFormalModelPublishesCompleteDataset 从公开运行入口验证整批写回和单条失败时不发布。
func TestFormalModelPublishesCompleteDataset(t *testing.T) {
	ctx := t.Context()
	config := operator.InvocationConfig{
		Kind: operator.ManagedAgentKind, ModelID: "fixture/gemini", Prompt: "检查机器人操作",
		AgentID: "agent_fixture", AgentVersion: 2, EnvironmentID: "env_fixture",
	}
	upstream := &formalModelUpstream{t: t, labels: []string{"success", "failure"}}
	connect := func(_ context.Context, actual operator.InvocationConfig) (modeltest.Upstream, string, error) {
		if actual != config {
			t.Fatal("正式运行没有使用固定的模型配置")
		}
		return upstream, "revision_fixture", nil
	}
	f := newExecutionFixtureWith(t, func(executors map[string]execution.OperatorExecutor) {
		executors[operator.ManagedAgentKind] = modelrun.NewExecutor(connect)
	})
	// 独立测试的启用事务由 TestModelTestAPI 验证；此处从已经通过测试的精确版本开始。
	f.operator.ID = "managed_fixture"
	f.operator.Category = operator.ManagedAgentCategory
	f.operator.Availability = "AVAILABLE"
	directory := store.NewOperatorDirectory(store.NewDatabase(f.db))
	if err := directory.RegisterVersion(ctx, domain.WorkspaceID, "execution-admin", f.operator, config); err != nil {
		t.Fatal(err)
	}
	run := func(key string) execution.View {
		t.Helper()
		response := call(f.routes, http.MethodPost, "/v1"+f.operatorPath(), publicToken, "", key, f.runBody())
		pending := decodeExecution(t, response, http.StatusAccepted)
		f.process(t)
		return decodeExecution(t, call(f.routes, http.MethodGet, "/v1/runs/"+pending.ID, publicToken, "", "", ""), http.StatusOK)
	}
	success := run("model-success")
	if success.Status != execution.Succeeded || success.Output == nil || success.Output.EpisodeCount != 2 || upstream.sent != 2 || upstream.queried != 2 {
		t.Fatalf("全部 Episode 完成后应发布完整结果：状态=%s，错误=%+v", success.Status, success.Failure)
	}
	frozen, err := f.datasets.Snapshot(ctx, domain.WorkspaceID, success.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	assertFormalModelOutput(t, f, *success.Output, frozen, upstream.labels)
	written := len(f.storage.result.bodies)
	*upstream = formalModelUpstream{t: t, labels: []string{"success", "invalid"}}
	assertExecutionFailure(t, run("model-invalid-second"), "INVALID_MODEL_RESULT")
	if upstream.sent != 2 || upstream.queried != 2 || len(f.storage.result.bodies) != written {
		t.Fatal("第二条 Episode 失败时不得写入只有首条结果的数据集")
	}
	items, err := f.datasets.Datasets(ctx, domain.WorkspaceID, "", dataset.LeRobotV3)
	if err != nil || len(items) != 3 {
		t.Fatal("共享目录只应包含原输入、预登记目标和成功发布的一套结果", err)
	}
}

// assertFormalModelOutput 核对发布快照、逐条标签关联和保留的源文件字节。
func assertFormalModelOutput(t *testing.T, f *executionFixture, output dataset.DatasetReference, input dataset.Snapshot, labels []string) {
	t.Helper()
	item, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, output.DatasetID)
	if err != nil || !item.PublishedResult {
		t.Fatal("无法找到已发布数据集", err)
	}
	published, err := f.datasets.Snapshot(t.Context(), domain.WorkspaceID, output.SnapshotID)
	if err != nil || published.DatasetID != output.DatasetID || len(published.Members) != len(input.Members) {
		t.Fatal("输出快照必须仍包含全部 Episode", err)
	}
	for key, original := range f.storage.source.bodies {
		file, ok := strings.CutPrefix(key, f.input.Location.Prefix)
		if !ok || !bytes.Equal(f.storage.result.bodies[item.Location.Prefix+file], original) {
			t.Fatalf("发布结果修改或丢失了原文件 %s", file)
		}
	}
	var manifest struct {
		Input  dataset.DatasetReference `json:"input"`
		Labels []struct {
			Index    int64  `json:"episode_index"`
			SampleID string `json:"sample_id"`
			Revision string `json:"input_revision"`
			Label    string `json:"label"`
		} `json:"labels"`
	}
	key := item.Location.Prefix + "pilas/annotations/model-labels-000001.v1.json"
	if err := json.Unmarshal(f.storage.result.bodies[key], &manifest); err != nil || manifest.Input.DatasetID != input.DatasetID || manifest.Input.SnapshotID != input.ID || len(manifest.Labels) != len(labels) {
		t.Fatal("结果必须包含引用冻结输入的完整标签清单", err)
	}
	members := make(map[int64]dataset.Sample, len(input.Members))
	for _, sample := range input.Members {
		members[sample.Episode.Index] = sample
	}
	for i, annotation := range manifest.Labels {
		if annotation.Index != int64(i) || annotation.Label != labels[i] {
			t.Fatal("不同 Episode 的标签或顺序错误")
		}
		sample, ok := members[annotation.Index]
		if !ok || annotation.SampleID != sample.ID || annotation.Revision != sample.Revision {
			t.Fatal("标签没有指向冻结样本和修订")
		}
	}
}
