// 本文件对已发布结果进行逐条校对。原录制、原任务及原标注保留，校对总是生成新数据集。
package dataset

import (
	"context"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/review"
)

// Correction 只允许按原有 Episode 和标注 ID 修改值或移除标注。
type Correction struct {
	Episode int64   `json:"episode"`
	ID      string  `json:"id"`
	Text    *string `json:"text"`
	Remove  bool    `json:"remove"`
}

// Review 指定新版本名称和本批次修改。
type Review struct {
	Name    string       `json:"name"`
	Changes []Correction `json:"changes"`
}

// PreparedReview 在事务外完成真实录制检查，事务中再锁定绑定。
type PreparedReview struct {
	source   string
	name     string
	snapshot ResultSnapshot
}

// PrepareReview 核验当前权限和不可变来源，批次中任何一处错误均不发布。
func (s *DatasetService) PrepareReview(ctx context.Context, id string, input Review) (PreparedReview, error) {
	input.Name = strings.TrimSpace(input.Name)
	if !validDatasetName(input.Name) || len(input.Changes) == 0 || len(input.Changes) > 1000 {
		return PreparedReview{}, domain.Problem("INVALID_INPUT", "changes", "请填写校对版本名称并提交 1 至 1000 项变更")
	}
	item, err := s.Detail(ctx, id)
	if err != nil {
		return PreparedReview{}, err
	}
	if item.Result == nil {
		return PreparedReview{}, domain.Problem("INVALID_INPUT", "dataset_id", "仅可校对已发布结果")
	}
	if err := s.VerifyWorkflowInput(ctx, []InputRevision{FreezeInput(id, *item.Result)}); err != nil {
		return PreparedReview{}, err
	}
	if err := correctSamples(item.Result.Samples, input.Changes); err != nil {
		return PreparedReview{}, err
	}
	return PreparedReview{source: id, name: input.Name, snapshot: *item.Result}, nil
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
		if i < 0 {
			return domain.Problem("INVALID_INPUT", "id", "标注不存在")
		}
		item := &sample.Annotations[i]
		action := review.IsAction(*item)
		if change.Remove {
			sample.Annotations = slices.Delete(sample.Annotations, i, i+1)
		} else {
			text := strings.TrimSpace(*change.Text)
			if err := review.ValidateCorrection(*item, text, float64(sample.Episode.Length)/sample.Episode.FPS); err != nil {
				return err
			}
			if action {
				copy := *sample
				if err := copy.ApplyActionSummary(text); err != nil {
					return domain.Problem("INVALID_INPUT", "segments", "动作分段缺少必填字段、交叠或超出时长")
				}
			}
			item.Text = text
		}
		// 修改旁路标注不能覆盖用户选择的主轨。删除主轨时不自动提升其他分支。
		if action && sample.PrimaryAction == change.ID {
			sample.Episode.ActionSegments = nil
			if change.Remove {
				sample.PrimaryAction = ""
			} else if err := sample.ApplyActionSummary(item.Text); err != nil {
				return err
			}
		}
	}
	return nil
}

// CommitReview 在幂等回执事务中发布新版本，拒绝删除后继续写入。
func (s *DatasetService) CommitReview(ctx context.Context, input PreparedReview) (string, error) {
	if err := s.CheckWorkflowBinding(ctx, []InputRevision{FreezeInput(input.source, input.snapshot)}); err != nil {
		return "", err
	}
	id := domain.ID("dataset_")
	return id, s.PublishWorkflowResult(ctx, id, input.name, input.snapshot)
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
	item, err := s.Detail(ctx, id)
	if err != nil {
		return Quality{}, err
	}
	if item.Result == nil {
		return Quality{}, domain.Problem("INVALID_INPUT", "dataset_id", "请选择结果数据集")
	}
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Quality{}, err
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
			if review.NeedsInspection(entry.Text) {
				inspect = true
			}
		}
		if inspect {
			result.Inspect = append(result.Inspect, sample.Episode.Index)
		}
	}
	return result, nil
}
