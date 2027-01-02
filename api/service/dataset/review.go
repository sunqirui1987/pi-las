// 本文件对原始录制和已发布结果进行逐条校对。原录制、原任务及原标注保留，可更新当前清单或另存。
package dataset

import (
	"context"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/review"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// manualTimeline 是没有主轨时由校对人创建的动作时间线，不能冒用算子身份。
const manualTimeline = review.ManualTimeline

// Correction 按 Episode 和标注 ID 修改或移除，人工建轨须同时核对录制修订。
type Correction struct {
	Revision string  `json:"input_revision,omitempty"`
	Episode  int64   `json:"episode"`
	ID       string  `json:"id"`
	Text     *string `json:"text"`
	Remove   bool    `json:"remove"`
}

// Review 以预览修订更新当前登记，只有显式指定新名称时才另存。
type Review struct {
	Name    string       `json:"name,omitempty"`
	Base    *string      `json:"result_revision,omitempty"`
	Changes []Correction `json:"changes"`
}

// ResultReplacement 仅传递可信清单引用与被替换的训练标注摘要。
type ResultReplacement struct {
	Previous entity.CloudFile
	Current  entity.CloudFile
	Labels   string
}

// PreparedReview 在事务外完成真实录制检查，事务中再锁定绑定。
type PreparedReview struct {
	replacement *ResultReplacement
	binding     InputRevision
	name        string
	result      PreparedResult
}

// PrepareReview 核验当前权限和不可变来源，批次中任何一处错误均不发布。
func (s *DatasetService) PrepareReview(ctx context.Context, id string, input Review) (PreparedReview, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Base == nil && !validDatasetName(input.Name) || input.Base != nil && input.Name != "" {
		return PreparedReview{}, domain.Problem("INVALID_INPUT", "result_revision", "请选择更新当前数据集或指定另存名称")
	}
	if len(input.Changes) == 0 || len(input.Changes) > 1000 {
		return PreparedReview{}, domain.Problem("INVALID_INPUT", "changes", "请提交 1 至 1000 项变更")
	}
	item, err := s.Detail(ctx, id)
	if err != nil {
		return PreparedReview{}, err
	}
	if item.Result == nil {
		// 原始录制可以添加人工标注，不能直接改写原件中的其他字段。
		for _, change := range input.Changes {
			if change.ID != manualTimeline || change.Remove || change.Revision == "" {
				return PreparedReview{}, domain.Problem("INVALID_INPUT", "changes", "原始录制仅支持按当前修订编辑动作时间线")
			}
		}
	}
	snapshot, err := s.CaptureWorkflowInput(ctx, id, nil)
	if err != nil {
		return PreparedReview{}, err
	}
	if snapshot.ResultRevision != item.Manifest.Digest || input.Base != nil && *input.Base != snapshot.ResultRevision {
		return PreparedReview{}, ReviewConflict()
	}
	root, err := s.ResultTarget(ctx)
	if err != nil {
		return PreparedReview{}, err
	}
	prepared := PreparedReview{binding: FreezeInput(id, snapshot), name: input.Name}
	if input.Base != nil {
		// 首次编辑原始录制时也固定原始标注，保证既有发布可按旧摘要取数。
		previous := item.Manifest
		labels, err := labelRevision(snapshot.Samples)
		if err != nil {
			return PreparedReview{}, err
		}
		if !item.IsResult {
			baseline, err := s.PrepareResult(ctx, root, snapshot)
			if err != nil {
				return PreparedReview{}, err
			}
			previous = baseline.index.File
		}
		if resultRoot(previous) != root {
			return PreparedReview{}, storage.NoReadRoute()
		}
		prepared.replacement = &ResultReplacement{Previous: previous, Labels: labels}
	}
	if err := correctSamples(snapshot.Samples, input.Changes); err != nil {
		return PreparedReview{}, err
	}
	prepared.result, err = s.PrepareResult(ctx, root, snapshot)
	if err != nil {
		return PreparedReview{}, err
	}
	if prepared.replacement != nil {
		prepared.replacement.Current = prepared.result.index.File
	}
	return prepared, nil
}

// ReviewConflict 防止过时预览覆盖其他成员已保存的校对。
func ReviewConflict() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "result_revision", "数据集已更新，请刷新后重新校对")
}

// correctSamples 对校对批次去重并同步动作轨道，删除选定的动作输出时清空主轨。
func correctSamples(samples []PreviewSample, changes []Correction) error {
	byID := make(map[int64]*PreviewSample, len(samples))
	for i := range samples {
		byID[samples[i].Episode.Index] = &samples[i]
	}
	seen := make(map[*PreviewSample]map[string]bool)
	for _, change := range changes {
		sample := byID[change.Episode]
		if sample == nil || seen[sample][change.ID] || change.Remove == (change.Text != nil) {
			return domain.Problem("INVALID_INPUT", "changes", "条目不存在、重复或修改方式不明确")
		}
		if seen[sample] == nil {
			seen[sample] = make(map[string]bool)
		}
		seen[sample][change.ID] = true
		i := slices.IndexFunc(sample.Annotations, func(item Annotation) bool { return item.ID == change.ID })
		if change.Revision != "" && change.Revision != sample.Revision {
			return previewRevisionChanged()
		}
		if i >= 0 && change.ID == manualTimeline {
			existing := sample.Annotations[i]
			if existing.Kind != "actions" || existing.OperatorID != "" || existing.Field != "actions" {
				return domain.Problem("INVALID_INPUT", "id", "人工时间线标识与已有标注冲突")
			}
			if sample.PrimaryAction == "" && change.Revision != "" && !change.Remove {
				sample.PrimaryAction = manualTimeline
			}
		}
		if i < 0 && change.ID == manualTimeline && !change.Remove && change.Revision != "" && sample.PrimaryAction == "" {
			i = len(sample.Annotations)
			sample.Annotations = append(sample.Annotations, Annotation{
				ID:    manualTimeline,
				Kind:  "actions",
				Node:  "人工标注",
				Field: "actions",
				Text:  `{"task_description":"","segments":[]}`,
			})
			sample.PrimaryAction = manualTimeline
		}
		if i < 0 {
			return domain.Problem("INVALID_INPUT", "id", "标注不存在")
		}
		item := &sample.Annotations[i]
		action := review.IsAction(*item)
		if change.Remove {
			sample.Annotations = slices.Delete(sample.Annotations, i, i+1)
			if action && sample.PrimaryAction == change.ID {
				sample.PrimaryAction = ""
				sample.Episode.ActionSegments = nil
				sample.TimelineCleared = true
			}
		} else {
			text := strings.TrimSpace(*change.Text)
			if err := review.ValidateCorrection(*item, text, float64(sample.Episode.Length)/sample.Episode.FPS); err != nil {
				return err
			}
			if action {
				// 主轨复用工作流的投影，旁路只在副本上校验，不能覆盖已选分支。
				projected := *sample
				if err := projected.ApplyActionSummary(text); err != nil {
					return domain.Problem("INVALID_INPUT", "segments", "动作分段缺少必填字段、交叠或超出时长")
				}
				if sample.PrimaryAction == change.ID {
					sample.Episode.ActionSegments = projected.Episode.ActionSegments
					sample.TimelineCleared = projected.TimelineCleared
				}
			}
			item.Text = text
		}
		if err := sample.ValidateAnnotations(); err != nil {
			return err
		}
	}
	return nil
}

// CommitReview 在幂等回执事务中切换清单或另存，拒绝删除后继续写入。
func (s *DatasetService) CommitReview(ctx context.Context, input PreparedReview) (string, error) {
	if input.replacement != nil {
		if err := s.checkPreparedResult(ctx, input.result); err != nil {
			return "", err
		}
		return input.binding.ID, s.repository.ReplaceResult(ctx, input.result.workspace, input.binding, *input.replacement)
	}
	if err := s.CheckWorkflowBinding(ctx, []InputRevision{input.binding}); err != nil {
		return "", err
	}
	id := domain.ID("dataset_")
	return id, s.PublishWorkflowResult(ctx, id, input.name, input.result)
}

// Quality 汇总全部 Episode 的标注覆盖与需要人工检查的条目，零命中不等同于模型错误。
type Quality struct {
	Total     int     `json:"total"`
	Annotated int     `json:"annotated"`
	Actions   int     `json:"actions"`
	Inspect   []int64 `json:"inspect"`
}

// Quality 只读取已发布的固定标注，计算有内容的覆盖率和时间轴总段数。
func (s *DatasetService) Quality(ctx context.Context, id string) (Quality, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Quality{}, err
	}
	item, err := s.datasetWithSamples(ctx, actor.WorkspaceID, id)
	if err != nil {
		return Quality{}, err
	}
	if item.Result == nil {
		return Quality{}, domain.Problem("INVALID_INPUT", "dataset_id", "请选择结果数据集")
	}
	if err := s.authorizeResult(ctx, actor.WorkspaceID, *item.Result); err != nil {
		return Quality{}, err
	}
	result := Quality{Total: len(item.Result.Samples), Inspect: []int64{}}
	for _, sample := range item.Result.Samples {
		inspect := len(sample.Annotations) == 0
		if !inspect {
			result.Annotated++
		}
		result.Actions += len(sample.Episode.ActionSegments)
		for _, entry := range sample.Annotations {
			if review.NeedsInspection(entry.Text) || review.TrainingAlert(entry) {
				inspect = true
			}
		}
		if inspect {
			result.Inspect = append(result.Inspect, sample.Episode.Index)
		}
	}
	return result, nil
}
