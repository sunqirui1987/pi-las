package modelrun

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
)

// fakeEvidence 记录每个 Episode 选择的确定性相机并返回冻结修订。
type fakeEvidence struct {
	members map[string]dataset.Sample
	cameras []string
	frames  int
}

// ReadTrajectory 返回指定冻结样本的最小有效轨迹。
func (f *fakeEvidence) ReadTrajectory(_ context.Context, sampleID string) (dataset.Trajectory, error) {
	member, ok := f.members[sampleID]
	if !ok {
		return dataset.Trajectory{}, errors.New("sample missing")
	}
	return dataset.Trajectory{Sample: member, Timestamps: []float64{0}}, nil
}

// ReadVideoEvidence 返回超过上限的画面，用于确认每个 Episode 独立裁剪。
func (f *fakeEvidence) ReadVideoEvidence(_ context.Context, _ dataset.Trajectory, camera string) (dataset.VideoEvidence, error) {
	f.cameras = append(f.cameras, camera)
	frames := make([]dataset.FrameEvidence, f.frames)
	for index := range frames {
		frames[index].JPEG = []byte{byte(index + 1)}
	}
	return dataset.VideoEvidence{Camera: camera, Frames: frames}, nil
}

// fakeUpstream 为每个 Episode 生成独立会话并返回固定安全标签。
type fakeUpstream struct {
	created  int
	sent     int
	maxBatch int
	label    string
}

// CreateTest 记录隔离会话数量。
func (f *fakeUpstream) CreateTest(_ context.Context, _ string) (string, error) {
	f.created++
	return "session", nil
}

// SendEvidence 记录单 Episode 的画面上限。
func (f *fakeUpstream) SendEvidence(_ context.Context, _ string, images [][]byte) (string, error) {
	f.sent++
	f.maxBatch = max(f.maxBatch, len(images))
	return "message", nil
}

// TestEvents 返回本次会话的安全终态。
func (f *fakeUpstream) TestEvents(_ context.Context, _, _ string) (string, bool, error) {
	return f.label, true, nil
}

// TestExecuteTransformsEveryFrozenEpisode 验证顺序、机位、隔离会话和标签 sidecar。
func TestExecuteTransformsEveryFrozenEpisode(t *testing.T) {
	members := []dataset.Sample{sample(9, "b", "rev-b"), sample(2, "a", "rev-a")}
	evidence := &fakeEvidence{members: map[string]dataset.Sample{"a": members[1], "b": members[0]}, frames: 20}
	upstream := &fakeUpstream{label: "success"}
	runner := NewRunner(connect(upstream, "revision-1"), evidence)
	checks := 0
	output, err := runner.ExecuteChecked(context.Background(), operator.InvocationConfig{Prompt: "classify"}, snapshot(members), bundle(members), func(context.Context) error {
		checks++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if upstream.created != 2 || upstream.sent != 2 || upstream.maxBatch != maxEvidenceFrames || checks != 6 {
		t.Fatalf("created=%d sent=%d batch=%d checks=%d", upstream.created, upstream.sent, upstream.maxBatch, checks)
	}
	if len(evidence.cameras) != 2 || evidence.cameras[0] != "cam-a" || evidence.cameras[1] != "cam-a" {
		t.Fatalf("cameras=%v", evidence.cameras)
	}
	if len(output.Files) != 2 || output.Files[1].Path != "pilas/annotations/model-labels-000001.v1.json" {
		t.Fatalf("files=%+v", output.Files)
	}
	var manifest labelsManifest
	if err := json.Unmarshal(output.Files[1].Content, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Labels) != 2 || manifest.Labels[0].SampleID != "a" || manifest.Labels[1].SampleID != "b" {
		t.Fatalf("labels=%+v", manifest.Labels)
	}
}

// TestExecuteEmptySnapshot 验证空数据集不连接模型且仍生成有效空清单。
func TestExecuteEmptySnapshot(t *testing.T) {
	output, err := new(Runner).Execute(context.Background(), operator.InvocationConfig{}, snapshot(nil), bundle(nil))
	if err != nil {
		t.Fatal(err)
	}
	var manifest labelsManifest
	if len(output.Files) != 2 || json.Unmarshal(output.Files[1].Content, &manifest) != nil || manifest.Labels == nil || len(manifest.Labels) != 0 {
		t.Fatalf("files=%+v manifest=%+v", output.Files, manifest)
	}
}

// TestExecuteRejectsRevisionChange 验证读取证据后不接受与冻结成员不一致的修订。
func TestExecuteRejectsRevisionChange(t *testing.T) {
	member := sample(1, "a", "frozen")
	changed := sample(1, "a", "changed")
	evidence := &fakeEvidence{members: map[string]dataset.Sample{"a": changed}, frames: 1}
	_, err := NewRunner(connect(&fakeUpstream{label: "success"}, "revision-1"), evidence).Execute(context.Background(), operator.InvocationConfig{}, snapshot([]dataset.Sample{member}), bundle([]dataset.Sample{member}))
	assertCode(t, err, "INPUT_REVISION_CHANGED")
}

// TestExecuteRejectsInvalidLabel 验证任意上游文本不会进入 bundle。
func TestExecuteRejectsInvalidLabel(t *testing.T) {
	member := sample(1, "a", "rev")
	evidence := &fakeEvidence{members: map[string]dataset.Sample{"a": member}, frames: 1}
	_, err := NewRunner(connect(&fakeUpstream{label: "raw model text"}, "revision-1"), evidence).Execute(context.Background(), operator.InvocationConfig{}, snapshot([]dataset.Sample{member}), bundle([]dataset.Sample{member}))
	assertCode(t, err, "INVALID_MODEL_RESULT")
}

// TestExecuteMarksChangedConnectionUnknown 验证创建会话后连接修订变化时不发送。
func TestExecuteMarksChangedConnectionUnknown(t *testing.T) {
	member := sample(1, "a", "rev")
	evidence := &fakeEvidence{members: map[string]dataset.Sample{"a": member}, frames: 1}
	upstream := &fakeUpstream{label: "success"}
	calls := 0
	connector := func(context.Context, operator.InvocationConfig) (modeltest.Upstream, string, error) {
		calls++
		return upstream, []string{"revision-1", "revision-2"}[min(calls-1, 1)], nil
	}
	_, err := NewRunner(connector, evidence).Execute(context.Background(), operator.InvocationConfig{}, snapshot([]dataset.Sample{member}), bundle([]dataset.Sample{member}))
	if !IsUnknownResult(err) || upstream.sent != 0 {
		t.Fatalf("err=%v sent=%d", err, upstream.sent)
	}
}

// TestExecuteHonorsContext 验证调用方截止后轮询只返回不可重发结果。
func TestExecuteHonorsContext(t *testing.T) {
	member := sample(1, "a", "rev")
	evidence := &fakeEvidence{members: map[string]dataset.Sample{"a": member}, frames: 1}
	upstream := &fakeUpstream{label: "success"}
	runner := NewRunner(connect(upstream, "revision-1"), evidence)
	runner.pollInterval = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := runner.Execute(ctx, operator.InvocationConfig{}, snapshot([]dataset.Sample{member}), bundle([]dataset.Sample{member}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

// TestExecuteCancellationAfterCreateIsUnknown 验证创建会话后取消不能触发协调器重发。
func TestExecuteCancellationAfterCreateIsUnknown(t *testing.T) {
	member := sample(1, "a", "rev")
	evidence := &fakeEvidence{members: map[string]dataset.Sample{"a": member}, frames: 1}
	upstream := &fakeUpstream{label: "success"}
	runner := NewRunner(connect(upstream, "revision-1"), evidence)
	ctx, cancel := context.WithCancel(context.Background())
	checks := 0
	_, err := runner.ExecuteChecked(ctx, operator.InvocationConfig{}, snapshot([]dataset.Sample{member}), bundle([]dataset.Sample{member}), func(context.Context) error {
		checks++
		if checks == 3 {
			cancel()
		}
		return nil
	})
	if !IsUnknownResult(err) || upstream.created != 1 || upstream.sent != 0 {
		t.Fatalf("err=%v created=%d sent=%d", err, upstream.created, upstream.sent)
	}
}

// connect 返回固定客户端和连接修订。
func connect(upstream modeltest.Upstream, revision string) modeltest.Connect {
	return func(context.Context, operator.InvocationConfig) (modeltest.Upstream, string, error) {
		return upstream, revision, nil
	}
}

// sample 构造包含乱序相机的冻结 Episode。
func sample(index int64, id, revision string) dataset.Sample {
	return dataset.Sample{
		ID: id, Revision: revision,
		Episode: dataset.Episode{
			Index: index, Length: 1, FPS: 30,
			Cameras: []dataset.CameraSegment{{Key: "cam-z"}, {Key: "cam-a"}},
		},
	}
}

// snapshot 构造正式运行固定的完整输入快照。
func snapshot(members []dataset.Sample) dataset.Snapshot {
	return dataset.Snapshot{ID: "snapshot-1", DatasetID: "dataset-1", Members: members}
}

// bundle 构造与快照对应的已验证载荷。
func bundle(members []dataset.Sample) dataset.Bundle {
	return dataset.Bundle{Files: []dataset.BundleFile{{Path: "meta/info.json", Content: []byte("source")}}}
}

// assertCode 核对安全业务错误，不依赖诊断文本。
func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != code {
		t.Fatalf("err=%v code=%s", err, code)
	}
}
