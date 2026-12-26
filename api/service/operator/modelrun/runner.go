// Package modelrun 对正式运行的完整冻结数据集逐 Episode 执行托管模型变换。
package modelrun

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
)

const defaultPollInterval = 2 * time.Second
const maxEvidenceFrames = 16

// EvidenceReader 从调用方已经授权的冻结快照读取轨迹和有限 JPEG 证据。
type EvidenceReader interface {
	// ReadTrajectory 从冻结数据包读取指定 Episode 的轨迹，不重新扫描可变源目录。
	ReadTrajectory(context.Context, string) (dataset.Trajectory, error)
	// ReadVideoEvidence 按同一 Episode 的轨迹及相机键抽取有限画面，对齐失败时返回错误。
	ReadVideoEvidence(context.Context, dataset.Trajectory, string) (dataset.VideoEvidence, error)
}

// Recheck 在每次模型外发前重新检查操作人、源和目标授权。
type Recheck func(context.Context) error

// Runner 只执行一次正式模型派发；调用方负责在调用前持久化 DISPATCHED。
type Runner struct {
	connect      modeltest.Connect
	data         EvidenceReader
	pollInterval time.Duration
}

// NewRunner 装配受限模型连接和冻结证据读取器，不启动后台任务。
func NewRunner(connect modeltest.Connect, data EvidenceReader) *Runner {
	return &Runner{connect: connect, data: data, pollInterval: defaultPollInterval}
}

// Execute 执行无需额外授权钩子的基础契约；正式协调器应调用 ExecuteChecked。
func (r *Runner) Execute(ctx context.Context, config operator.InvocationConfig, snapshot dataset.Snapshot, bundle dataset.Bundle) (dataset.Bundle, error) {
	return r.ExecuteChecked(ctx, config, snapshot, bundle, nil)
}

// ExecuteChecked 逐个处理真实 Episode，全部成功后才返回追加标签清单的 bundle。
// 创建会话或发送后发生的任何不确定结果均禁止重发，由协调器结束已派发节点。
func (r *Runner) ExecuteChecked(ctx context.Context, config operator.InvocationConfig, snapshot dataset.Snapshot, bundle dataset.Bundle, recheck Recheck) (dataset.Bundle, error) {
	if err := validateInput(snapshot, bundle); err != nil {
		return dataset.Bundle{}, err
	}
	if len(snapshot.Members) > 0 && (r == nil || r.connect == nil || r.data == nil) {
		return dataset.Bundle{}, problem("MANAGED_AGENTS_UNAVAILABLE", "正式模型运行依赖不完整")
	}
	members := append([]dataset.Sample(nil), snapshot.Members...)
	slices.SortStableFunc(members, compareSamples)
	manifest := labelsManifest{
		SchemaVersion: 1,
		Input: dataset.DatasetReference{
			DatasetID:    snapshot.DatasetID,
			SnapshotID:   snapshot.ID,
			Format:       dataset.LeRobotV3,
			EpisodeCount: len(members),
		},
		Labels: make([]episodeLabel, 0, len(members)),
	}
	for _, member := range members {
		label, err := r.executeEpisode(ctx, config, member, recheck)
		if err != nil {
			return dataset.Bundle{}, err
		}
		manifest.Labels = append(manifest.Labels, episodeLabel{
			SampleID:      member.ID,
			InputRevision: member.Revision,
			EpisodeIndex:  member.Episode.Index,
			Label:         label,
		})
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		return dataset.Bundle{}, problem("MODEL_OUTPUT_INVALID", "无法生成模型标签清单")
	}
	return bundle.AddModelLabels(body)
}

// executeEpisode 为一个 Episode 创建隔离会话，并只在连接修订未变化时发送有限 JPEG。
func (r *Runner) executeEpisode(ctx context.Context, config operator.InvocationConfig, member dataset.Sample, recheck Recheck) (string, error) {
	episodeContext, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := check(episodeContext, recheck); err != nil {
		return "", err
	}
	trajectory, err := r.data.ReadTrajectory(episodeContext, member.ID)
	if err != nil {
		return "", err
	}
	if trajectory.Sample.ID != member.ID || trajectory.Sample.Revision != member.Revision {
		return "", problem("INPUT_REVISION_CHANGED", "轨迹与冻结 Episode 的修订不一致")
	}
	camera, err := firstCamera(member)
	if err != nil {
		return "", err
	}
	evidence, err := r.data.ReadVideoEvidence(episodeContext, trajectory, camera)
	if err != nil {
		return "", err
	}
	images := make([][]byte, 0, len(evidence.Frames))
	for _, frame := range evidence.Frames[:min(len(evidence.Frames), maxEvidenceFrames)] {
		if len(frame.JPEG) == 0 {
			return "", problem("MODEL_EVIDENCE_UNAVAILABLE", "模型证据包含空画面")
		}
		images = append(images, frame.JPEG)
	}
	if len(images) == 0 {
		return "", problem("MODEL_EVIDENCE_UNAVAILABLE", "Episode 没有可发送的抽样画面")
	}
	client, revision, err := r.connect(episodeContext, config)
	if err != nil || revision == "" {
		return "", problem("MANAGED_AGENTS_UNAVAILABLE", "模型连接不可用")
	}
	if err := check(episodeContext, recheck); err != nil {
		return "", err
	}
	session, err := client.CreateTest(episodeContext, config.Prompt)
	if err != nil || session == "" {
		return "", unknown()
	}
	if err := check(episodeContext, recheck); err != nil {
		if episodeContext.Err() != nil {
			return "", unknown()
		}
		return "", err
	}
	confirmed, currentRevision, err := r.connect(episodeContext, config)
	if err != nil || currentRevision != revision {
		return "", unknown()
	}
	message, err := confirmed.SendEvidence(episodeContext, session, images)
	if err != nil || message == "" {
		return "", unknown()
	}
	return r.awaitLabel(episodeContext, confirmed, session, message)
}

// awaitLabel 只轮询原会话和消息，不在失败或取消后重新派发。
func (r *Runner) awaitLabel(ctx context.Context, upstream modeltest.Upstream, session, message string) (string, error) {
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()
	for {
		label, complete, err := upstream.TestEvents(ctx, session, message)
		if complete {
			if err != nil || !validLabel(label) {
				return "", modeltest.TerminalResultProblem(err)
			}
			return label, nil
		}
		select {
		case <-ctx.Done():
			return "", unknown()
		case <-ticker.C:
		}
	}
}

// compareSamples 按 Episode 索引和样本标识固定模型派发与清单顺序。
func compareSamples(left, right dataset.Sample) int {
	if left.Episode.Index < right.Episode.Index {
		return -1
	}
	if left.Episode.Index > right.Episode.Index {
		return 1
	}
	if left.ID < right.ID {
		return -1
	}
	if left.ID > right.ID {
		return 1
	}
	return 0
}

// firstCamera 以相机键排序选择固定机位，避免依赖源索引的偶然顺序。
func firstCamera(member dataset.Sample) (string, error) {
	keys := make([]string, 0, len(member.Episode.Cameras))
	for _, camera := range member.Episode.Cameras {
		if camera.Key != "" {
			keys = append(keys, camera.Key)
		}
	}
	if len(keys) == 0 {
		return "", problem("MODEL_EVIDENCE_UNAVAILABLE", "Episode 没有可用相机")
	}
	slices.Sort(keys)
	return keys[0], nil
}

// validateInput 确认 bundle 确实对应本次冻结快照，禁止串用其他节点输入。
func validateInput(snapshot dataset.Snapshot, bundle dataset.Bundle) error {
	if snapshot.ID == "" || snapshot.DatasetID == "" ||
		len(bundle.Files) == 0 {
		return problem("INVALID_DATASET_BUNDLE", "输入 bundle 与冻结快照不一致")
	}
	return nil
}

// check 执行可选的授权复查，并优先保留调用方取消语义。
func check(ctx context.Context, recheck Recheck) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if recheck == nil {
		return nil
	}
	if err := recheck(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

// validLabel 只接受产品协议允许持久化的三个安全标签。
func validLabel(label string) bool {
	return label == "success" || label == "failure" || label == "unknown"
}

// unknown 表示会话创建或证据发送后无法确认结果，调用方不得重试模型。
func unknown() error {
	return problem("MODEL_RESULT_UNKNOWN", "无法确认模型结果，禁止重新发送")
}

// problem 构造不会包含上游原文、地址或凭证的固定诊断。
func problem(code, message string) error {
	return domain.Problem(code, "", message)
}

// IsUnknownResult 供协调器识别必须终止且不能重发的模型结果。
func IsUnknownResult(err error) bool {
	var problem *domain.Error
	return errors.As(err, &problem) && problem.Code == "MODEL_RESULT_UNKNOWN"
}

// labelsManifest 是可安全随数据集持久化的版本化标签清单。
type labelsManifest struct {
	SchemaVersion int                      `json:"schema_version"`
	Input         dataset.DatasetReference `json:"input"`
	Labels        []episodeLabel           `json:"labels"`
}

// episodeLabel 通过冻结身份关联标签，不携带画面、轨迹或对象位置。
type episodeLabel struct {
	SampleID      string `json:"sample_id"`
	InputRevision string `json:"input_revision"`
	EpisodeIndex  int64  `json:"episode_index"`
	Label         string `json:"label"`
}
