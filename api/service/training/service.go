// Package training 管理成员的训练数据发布和授权。训练器仅在用户环境中运行。
package training

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Repository 在回执事务内写入计划，读取按工作台和本人隔离。
type Repository interface {
	// Published 只返回当前 Key 已关联的发布及其创建者。
	Published(context.Context, auth.Identity, string) (Plan, string, error)
	// Bind 更新本人发布的 Key 关联，不改动清单。
	Bind(context.Context, auth.Identity, string, string) error
	// Delete 删除本人发布和其训练授权。
	Delete(context.Context, auth.Identity, string) error
	// Create 同步提交固定清单。
	Create(context.Context, auth.Identity, Plan) error
	// Plans 按编号读取或返回最近的本人记录。
	Plans(context.Context, auth.Identity, string) ([]Plan, error)
}

// Datasets 只消费工作台已授权的固定数据能力。
type Datasets interface {
	// TrainingInput 在事务外读取特征和清单修订。
	TrainingInput(context.Context, string) (dataset.TrainingInput, error)
	// CheckWorkflowBinding 在回执事务内锁定登记与来源授权。
	CheckWorkflowBinding(context.Context, []dataset.InputRevision) error
	// TrainingIndex 按已发布版本建立逻辑分片索引。
	TrainingIndex(context.Context, string, string, string) (*dataset.TrainingIndex, error)
	// TrainingShard 核对当前登记与对象授权并返回一个分片。
	TrainingShard(context.Context, string, *dataset.TrainingIndex, string) ([]byte, error)
}

// Members 重新核对创建发布的账号是否仍然启用。
type Members interface {
	// ResolveWorkspace 重新建立已核验的成员范围。
	ResolveWorkspace(context.Context, string, string) (auth.Identity, error)
}

// TrainingService 复用工作台认证和数据集服务，限制并发读取的分片数。
type TrainingService struct {
	repository Repository
	cloud      dataset.ResultWriter
	datasets   Datasets
	slots      chan struct{}
	members    Members
	keys       auth.KeyResolver
	mu         sync.Mutex
	indexes    map[string]*dataset.TrainingIndex
}

// NewTrainingService 注入计划仓储和数据集服务。
func NewTrainingService(repository Repository, datasets Datasets, members Members, keys auth.KeyResolver, cloud dataset.ResultWriter) *TrainingService {
	return &TrainingService{
		repository: repository,
		cloud:      cloud,
		members:    members,
		keys:       keys,
		indexes:    make(map[string]*dataset.TrainingIndex),
		datasets:   datasets,
		slots:      make(chan struct{}, 2),
	}
}

// Request 只接受有序登记编号和有界模板参数。确认时须携带预检摘要。
type Request struct {
	TimelineChoices map[string]string `json:"timeline_choices,omitempty"`
	Name            string            `json:"name"`
	Merge           bool              `json:"merge"`
	IDs             []string          `json:"dataset_ids"`
	Template        string            `json:"template"`
	Horizon         int               `json:"horizon"`
	Validation      int               `json:"validation_percent"`
	Revision        string            `json:"revision,omitempty"`
}

// Source 以输出序号划分完整 Episode，保留原始登记修订供 SDK 核对。
type Source struct {
	ExportIssues []string                `json:"export_issues,omitempty"`
	Groups       []int                   `json:"groups,omitempty"`
	Excluded     []int                   `json:"excluded"`
	Labels       string                  `json:"labels"`
	IsResult     bool                    `json:"is_result"`
	DisplayName  string                  `json:"display_name"`
	ID           string                  `json:"dataset_id"`
	Alias        string                  `json:"alias"`
	Revision     string                  `json:"revision"`
	Profile      dataset.TrainingProfile `json:"profile"`
	Lengths      []int64                 `json:"lengths"`
	Train        []int                   `json:"train"`
	Validation   []int                   `json:"validation"`
	Bytes        int64                   `json:"bytes"`
}

// Plan 仅保存用于重建训练输入的不可变业务参数。
type Plan struct {
	TimelineChoices map[string]string  `json:"timeline_choices,omitempty"`
	Conflicts       []TimelineConflict `json:"timeline_conflicts,omitempty"`
	// File 仅用于服务端核对七牛发布清单，不进入回执、清单或下载包。
	File              entity.CloudFile `json:"-"`
	APIKeyID          string           `json:"api_key_id,omitempty"`
	ValidationPercent int              `json:"validation_percent"`
	Name              string           `json:"name"`
	Quality           Quality          `json:"quality"`
	Overlaps          []Overlap        `json:"overlaps,omitempty"`
	Version           int              `json:"version"`
	ID                string           `json:"plan_id,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
	Template          string           `json:"template"`
	Horizon           int              `json:"horizon"`
	Revision          string           `json:"revision"`
	Sources           []Source         `json:"sources"`
	Issues            []string         `json:"issues"`
}

// Prepared 的私有绑定不会进入 HTTP 响应或用户的下载文件。
type Prepared struct {
	Plan     Plan
	bindings []dataset.InputRevision
}

// Prepare 预检与提交共用有序划分，避免浏览器传入伪造的身份、特征或来源修订。
func (s *TrainingService) Prepare(ctx context.Context, r Request) (Prepared, error) {
	if _, err := auth.RequireMember(ctx); err != nil {
		return Prepared{}, err
	}
	if len(r.IDs) < 1 || len(r.IDs) > 64 || r.Horizon < 1 || r.Horizon > 256 || r.Validation < 0 || r.Validation > 50 {
		return Prepared{}, domain.Problem("INVALID_INPUT", "selection", "请选择 1 至 64 个数据集、1 至 256 步动作和 0 至 50% 验证比例")
	}
	switch r.Template {
	case "python", "pi07", "lingbot":
	default:
		return Prepared{}, domain.Problem("INVALID_INPUT", "template", "不支持此接入模板")
	}
	name := strings.TrimSpace(r.Name)
	if len([]rune(name)) > 80 || strings.ContainsAny(name, "\r\n\x00") {
		return Prepared{}, domain.Problem("INVALID_INPUT", "name", "训练数据集名称最多 80 个字符，不能含有换行")
	}
	plan := Plan{
		ValidationPercent: r.Validation,
		Name:              name,
		Version:           2,
		Template:          r.Template,
		Horizon:           r.Horizon,
		Issues:            []string{},
	}
	var prepared Prepared
	ids := make(map[string]bool)
	unique := make(map[string]*observation)
	var ordered []*observation
	layouts := make(map[string]int)
	for i, id := range r.IDs {
		if strings.TrimSpace(id) == "" || len(id) > 128 || ids[id] {
			return Prepared{}, domain.Problem("INVALID_INPUT", "dataset_ids", "请检查重复或无效的数据集编号")
		}
		ids[id] = true
		input, err := s.datasets.TrainingInput(ctx, id)
		if err != nil {
			return Prepared{}, err
		}
		prepared.bindings = append(prepared.bindings, input.Binding)
		src := Source{
			ID:           id,
			Labels:       input.Labels,
			Excluded:     []int{},
			DisplayName:  input.DisplayName,
			IsResult:     input.IsResult,
			Alias:        fmt.Sprintf("set-%02d", i+1),
			Revision:     input.Revision,
			Profile:      input.Profile,
			ExportIssues: input.ExportIssues,
			Lengths:      input.Lengths,
			Bytes:        input.Bytes,
			Train:        []int{},
			Validation:   []int{},
		}
		if input.MissingTask {
			plan.Issues = append(plan.Issues, src.Alias+" 缺少真实任务指令，请补充原始目录的任务声明")
		}
		if input.Oversize {
			plan.Issues = append(plan.Issues, src.Alias+" 存在超过 128 MiB 的文件，请先将录制重新分片")
		}
		src.Groups = make([]int, len(input.Samples))
		for position, sample := range input.Samples {
			bit := uint64(1) << i
			obs := unique[sample]
			if obs == nil {
				obs = &observation{revision: input.Binding.Revisions[position]}
				unique[sample] = obs
				ordered = append(ordered, obs)
				layout := input.Layouts[position]
				if layouts[layout] == 0 {
					layouts[layout] = len(layouts) + 1
				}
				src.Groups[position] = layouts[layout]
				src.Train = append(src.Train, position)
			} else {
				if obs.mask&bit != 0 || obs.revision != input.Binding.Revisions[position] {
					return Prepared{}, domain.Problem("INPUT_REVISION_CHANGED", "revision", "同一示范存在不一致的录制版本，请重新核对来源")
				}
				src.Excluded = append(src.Excluded, position)
			}
			obs.mask |= bit
			evidence := input.Evidence[position]
			obs.combine(evidence)
			if evidence.Timeline || evidence.Cleared {
				obs.options = append(obs.options, timelineOption{Alias: src.Alias, Position: position, Cleared: evidence.Cleared, Steps: evidence.Steps, evidence: evidence})
				obs.id = sample
			}
		}
		if r.Template != "python" {
			if len(src.Profile.Cameras) == 0 || len(src.Profile.Action) == 0 || len(src.Profile.State) == 0 {
				plan.Issues = append(plan.Issues, src.Alias+" 缺少相机、状态或真实动作，请补采或选择通用读取")
			}
			if r.Template == "lingbot" && !supportsLingBot(src.Profile) {
				plan.Issues = append(plan.Issues, src.Alias+" 灵波模板需要 SO-101 原始六轴顺序、整数帧率和 front、wrist 双机位")
			}
			if input.Mixed || i > 0 && !src.Profile.Matches(plan.Sources[0].Profile) {
				plan.Issues = append(plan.Issues, src.Alias+" 机型、帧率、机位或轴定义不一致，请拆分选择")
			}
		}
		plan.Sources = append(plan.Sources, src)
	}
	if plan.Name == "" {
		plan.Name = plan.Sources[0].DisplayName
		if len(plan.Sources) > 1 {
			plan.Name = fmt.Sprintf("%s 等 %d 个来源", plan.Name, len(plan.Sources))
		}
	}
	if err := plan.selectTimelines(ordered, r.TimelineChoices); err != nil {
		return Prepared{}, err
	}
	plan.Overlaps = overlaps(ordered, plan.Sources)
	plan.Quality = score(ordered)
	plan.split(len(layouts))
	payload, err := json.Marshal(plan)
	if err != nil {
		return Prepared{}, err
	}
	plan.Revision = fmt.Sprintf("%x", sha256.Sum256(payload))
	prepared.Plan = plan
	return prepared, nil
}

// Overlap 只公开共用同一批示范的来源别名及条数，不传回原始样本标识。
type Overlap struct {
	Aliases []string `json:"aliases"`
	Count   int      `json:"count"`
}

// overlaps 以完全相同的来源组合聚合，确定顺序以保证两次预检摘要一致。
func overlaps(ordered []*observation, sources []Source) []Overlap {
	counts := make(map[uint64]int)
	for _, obs := range ordered {
		mask := obs.mask
		if mask&(mask-1) != 0 {
			counts[mask]++
		}
	}
	var groups []Overlap
	for _, mask := range slices.Sorted(maps.Keys(counts)) {
		group := Overlap{Count: counts[mask]}
		for index, source := range sources {
			if mask&(1<<index) != 0 {
				group.Aliases = append(group.Aliases, source.Alias)
			}
		}
		groups = append(groups, group)
	}
	return groups
}

// supportsLingBot 严格匹配随包示例使用的机位和原始关节顺序，量纲仍需人工确认。
func supportsLingBot(p dataset.TrainingProfile) bool {
	axes := []string{
		"shoulder_pan.pos", "shoulder_lift.pos", "elbow_flex.pos",
		"wrist_flex.pos", "wrist_roll.pos", "gripper.pos",
	}
	cameras := []string{"observation.images.front", "observation.images.wrist"}
	return (p.Robot == "so_follower" || p.Robot == "so101_follower") &&
		p.FPS == float64(int(p.FPS)) && slices.Equal(p.Cameras, cameras) &&
		slices.Equal(p.State, axes) && slices.Equal(p.Action, axes)
}

// PreparePublication 在事务外按发布内容写入七牛。相同选集重试复用同一对象，不上传授权信息。
func (s *TrainingService) PreparePublication(ctx context.Context, r Request) (Prepared, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Prepared{}, err
	}
	p, err := s.Prepare(ctx, r)
	if err != nil {
		return Prepared{}, err
	}
	if r.Revision == "" || r.Revision != p.Plan.Revision {
		return Prepared{}, domain.Problem("INPUT_REVISION_CHANGED", "revision", "预检已变化，请重新核对数据")
	}
	if len(p.Plan.Overlaps) > 0 && !r.Merge {
		return Prepared{}, domain.Problem("INVALID_INPUT", "dataset_ids", "请先处理重复示范，再发布训练数据")
	}
	if len(p.Plan.Issues) > 0 {
		return Prepared{}, domain.Problem("INVALID_INPUT", "template", "请解决预检中列出的问题，再发布训练数据")
	}
	root, err := cloudfile.Target(ctx, s.cloud, actor.WorkspaceID)
	if err != nil {
		return Prepared{}, err
	}
	body, err := json.Marshal(p.Plan)
	if err != nil {
		return Prepared{}, err
	}
	key := storage.TrainPrefix + cloudfile.Digest([]byte(actor.WorkspaceID)) + "/" + cloudfile.Digest(body) + "/manifest.json"
	p.Plan.File, err = cloudfile.Write(ctx, s.cloud, actor.WorkspaceID, root, key, body)
	if err != nil {
		return Prepared{}, err
	}
	return p, nil
}

// Commit 只在回执事务内执行。核对已写入的内容后锁定全部来源，失败时连同回执一起回滚。
func (s *TrainingService) Commit(ctx context.Context, r Request, p Prepared) (Plan, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Plan{}, err
	}
	body, err := json.Marshal(p.Plan)
	if err != nil || p.Plan.File.Digest != cloudfile.Digest(body) || r.Revision != p.Plan.Revision {
		return Plan{}, domain.Problem("INPUT_REVISION_CHANGED", "revision", "发布清单与预检不一致")
	}
	root := storage.Location{ConnectionID: p.Plan.File.ConnectionID, Bucket: p.Plan.File.Bucket, Prefix: p.Plan.File.Prefix}
	if err := s.cloud.CheckResultRoot(ctx, actor.WorkspaceID, root); err != nil {
		return Plan{}, err
	}
	if err := s.datasets.CheckWorkflowBinding(ctx, p.bindings); err != nil {
		return Plan{}, err
	}
	plan := p.Plan
	plan.ID = domain.ID("train_")
	plan.CreatedAt = time.Now().UTC().Truncate(time.Microsecond)
	if err := s.repository.Create(ctx, actor, plan); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

// Plans 只读取当前成员本人在本工作台创建的清单，不返回原始对象位置。
func (s *TrainingService) Plans(ctx context.Context, id string) ([]Plan, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	plans, err := s.repository.Plans(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if id != "" && len(plans) != 1 {
		return nil, domain.Problem("NOT_FOUND", "plan_id", "未找到发布记录")
	}
	return plans, nil
}
