// 本文件把工作流的固定输入和连接修订关联到原算子任务，不保存视频正文。
package operatortask

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// WorkflowSnapshot 的步骤映射仅供运行使用，发布时只提取结果清单。
type WorkflowSnapshot struct {
	// Counts 固定本次执行范围内各卡的录制数，禁止用总输出数替代分支输入数。
	Counts map[string]int `json:"counts,omitempty"`
	// Parents 固定各工作节点的直接上游，供重启后继续调度。
	Parents map[string][]string `json:"dependencies,omitempty"`
	// Actions 为每条录制保留唯一的主时间线来源。
	Actions map[int64]string `json:"actions,omitempty"`
	// WorkflowInput 保留恢复取片所需的输入绑定。
	dataset.WorkflowInput
	Parallelism int
	ResumeID    string
	Calls       map[int]EpisodeCall `json:"calls"`
}

// EpisodeCall 以步骤位置固定单条输入和外发边界；动态文本只从同条前序检查点获取。
type EpisodeCall struct {
	SchemaVersion int
	Outputs       []operator.Field
	Key           string
	Template      string

	Output     operator.Field
	Bindings   []BoundField
	PerEpisode bool
	Seconds    float64

	// WindowStart 和 WindowEnd 是相对 Episode 的秒数，结束值为零表示整段。
	WindowStart float64
	WindowEnd   float64
	Partial     bool
	InputType   string
	Mapping     operator.EpisodeMapping
	Operator    string
	Config      string
	Connection  string
	External    string
	ResultField string
	Kind        string
	Camera      string
}

// BoundField 固定一个输入的同条前序位置或经过校验的静态值，禁止客户端写入位置。
type BoundField struct {
	Field     operator.Field
	Source    string
	Path      string
	Position  int
	Value     string
	Transform string
	Identity  string
}

// WorkflowOperator 一次读取预检需要的实现和实际依赖。
func (s *TaskService) WorkflowOperator(ctx context.Context, workspace, id string) (operator.Registration, ExecutionBinding, error) {
	entry, err := s.catalog.Lookup(ctx, workspace, id)
	if err != nil {
		return entry, ExecutionBinding{}, err
	}
	state, err := s.executionBinding(ctx, workspace, entry.Definition.Dependency)
	return entry, state, err
}

// Matches 核对已受理运行固定的策略和连接修订。
func (c EpisodeCall) Matches(def operator.TaskDefinition, revision string) bool {
	sameDependency := c.Config == def.Dependency.ConfigRevision && c.Connection == revision && c.External == def.ExternalData
	template, ok := def.Workflow.Template(c.Template)
	_, video := operator.LookupField(template.Inputs, "/video")
	sameInput := ok && c.SchemaVersion == def.Workflow.Version && c.InputType == def.InputType && (c.Kind == "video") == video
	return c.Operator == def.ID && sameDependency && sameInput && c.Mapping == def.EpisodeMapping && c.ResultField == def.JSONResultField
}

// Validate 映射后仍使用算子实现校验，独立入口不开放片段方式。
func (c EpisodeCall) Validate(entry operator.Registration, data json.RawMessage) error {
	if err := validateTaskInput(entry.Definition, data, "source"); err != nil {
		return err
	}
	return c.validateBusinessInput(entry, data)
}

// validateBusinessInput 只接受已通过公共格式检查的输入，内部视频不得自行提供媒体地址。
func (c EpisodeCall) validateBusinessInput(entry operator.Registration, data json.RawMessage) error {
	if c.Kind != "video" {
		return entry.Implementation.ValidateInput(data)
	}
	validator, ok := entry.Implementation.(operator.EpisodeValidator)
	if !ok || c.External == "" || c.Camera == "" {
		return forbiddenEpisode()
	}
	return validator.ValidateEpisodeInput(data)
}

// forbiddenEpisode 统一隐藏失效父运行和片段信息。
func forbiddenEpisode() error {
	return domain.Problem("FORBIDDEN", "", "本次工作节点调用缺少有效的运行授权")
}

// workflowInput 在读取时复核父运行和原身份，在派发标记事务中只锁定父运行和数据集绑定。
func (s *TaskService) workflowInput(ctx context.Context, task entity.OperatorTask, def operator.TaskDefinition, dispatch *operator.TaskCall) error {
	lock := dispatch == nil
	actor, err := s.accounts.ResolveWorkspace(ctx, task.Subject, task.WorkspaceID)
	if err != nil {
		return err
	}
	ctx = auth.WithIdentity(ctx, actor)
	row, step, err := s.repository.WorkflowParent(ctx, task, lock)
	if err != nil {
		return err
	}
	var snapshot WorkflowSnapshot
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return err
	}
	call := snapshot.Calls[step.Position]
	if !time.Now().Before(row.DeadlineAt) || !call.Matches(def, task.ConnectionRevision) {
		return forbiddenEpisode()
	}
	if lock {
		return s.datasets.CheckWorkflowBinding(ctx, snapshot.WorkflowInput.Bindings)
	}
	for _, sample := range snapshot.Samples {
		if sample.Episode.Index != step.Episode {
			continue
		}
		if call.External == "" {
			// 本地步骤也必须有当前运行的一条确切关联，不能借工作流用途独立调用。
			return nil
		}
		// 视频可能还绑定其他分支的标注。取片只核验实际目录，多输入外发还须复核其余来源。
		if call.Kind != "video" || len(snapshot.Bindings) > 1 {
			if err := s.datasets.VerifyWorkflowInput(ctx, snapshot.WorkflowInput.Bindings); err != nil {
				return err
			}
		}
		if call.Kind != "video" {
			return nil
		}
		camera, duration, err := dataset.WorkflowCamera(sample, call.Camera)
		if err != nil {
			return err
		}
		logging.FromContext(ctx).InfoContext(ctx, "workflow.clip_requested", "run_id", row.ID, "node_id", step.NodeID, "episode", step.Episode, "task_id", task.ID)
		if call.WindowEnd > 0 {
			if call.WindowEnd > duration || call.WindowStart < 0 || call.WindowStart >= call.WindowEnd {
				return forbiddenEpisode()
			}
			duration = call.WindowEnd - call.WindowStart
		}
		media, ok := snapshot.Media[step.Episode]
		if !ok || media.DatasetID == "" {
			return forbiddenEpisode()
		}
		selection := dataset.VideoSelection{
			Episode:     int(media.Episode),
			Camera:      camera,
			Revision:    sample.Revision,
			WaitForSlot: true,
			WindowStart: call.WindowStart,
			WindowEnd:   call.WindowEnd,
		}
		// LAS 只签发已核验的公开短片。链接和模型视频都只驻留在本次调用中。
		if def.Dependency.Connection == operator.LASConnection {
			dispatch.SampleVideoURL, err = s.datasets.SampleVideoURL(ctx, media.DatasetID, selection)
			return err
		}
		clip, err := s.datasets.PreviewVideo(ctx, media.DatasetID, selection)
		if err == nil && len(clip) == 0 {
			return forbiddenEpisode()
		}
		dispatch.EpisodeClip = clip
		dispatch.ClipSeconds = duration
		return err
	}
	return forbiddenEpisode()
}
