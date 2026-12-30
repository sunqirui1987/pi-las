// 本文件对已发布结果进行逐条校对。原录制、原任务及原标注保留，校对总是生成新数据集。
package dataset

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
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
	if err := s.VerifyWorkflowInput(ctx, id, *item.Result); err != nil {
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
		action := isAction(*item)
		if change.Remove {
			sample.Annotations = slices.Delete(sample.Annotations, i, i+1)
		} else {
			text := strings.TrimSpace(*change.Text)
			if err := validateCorrection(*item, text, float64(sample.Episode.Length)/sample.Episode.FPS); err != nil {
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

// isAction 使用字段声明及可独立识别的动作摘要确定轨道来源。
func isAction(item Annotation) bool {
	if item.Kind != "" {
		return item.Kind == "actions"
	}
	var value struct {
		Task     string          `json:"task_description"`
		Segments json.RawMessage `json:"segments"`
	}
	return json.Unmarshal([]byte(item.Text), &value) == nil && value.Task != "" && value.Segments != nil
}

// reviewSpan 校验人工填写的时间窗和候选说明，允许合法的空列表。
type reviewSpan struct {
	Start       *float64 `json:"start"`
	End         *float64 `json:"end"`
	Description string   `json:"description"`
	Arm         string   `json:"arm"`
	Evidence    string   `json:"evidence"`
}

// valid 要求秒数在该条播放区间内，零秒起点有效。
func (span reviewSpan) valid(seconds float64) bool {
	return span.Start != nil && span.End != nil && *span.Start >= 0 && *span.Start < *span.End && *span.End <= seconds
}

// reviewValue 只检查与标注业务相关的字段，不解释自定义算子文本。
type reviewValue struct {
	Task     string       `json:"task_description"`
	Segments []reviewSpan `json:"segments"`
	Objects  []struct {
		Category  string `json:"category"`
		Instances []struct {
			ID           string       `json:"id"`
			Name         string       `json:"name"`
			Description  string       `json:"description"`
			Interactions []reviewSpan `json:"interactions"`
		} `json:"instances"`
	} `json:"objects"`
}

// reviewedObjectID 与交互物品识别约定的编号保持一致。
var reviewedObjectID = regexp.MustCompile(`^obj_[0-9]{3,}$`)

// validateCorrection 保留原结构，拒绝非法时间、重复实例或破坏下游解析的修改。
func validateCorrection(item Annotation, text string, duration float64) error {
	invalid := domain.Problem("INVALID_INPUT", "text", "请检查标注格式、物品编号、时间范围和必填字段")
	if text == "" || len(text) > 64<<10 || strings.ContainsRune(text, 0) {
		return invalid
	}
	// 自定义算子允许文本。结构化输出校对后应保留顶层集合类型。
	original := strings.TrimSpace(item.Text)
	if json.Valid([]byte(original)) && (original[0] == '{' || original[0] == '[') && text[0] != original[0] {
		return invalid
	}
	var before, after reviewValue
	if json.Unmarshal([]byte(item.Text), &before) != nil {
		if json.Valid([]byte(item.Text)) && !json.Valid([]byte(text)) {
			return invalid
		}
		return nil
	}
	if json.Unmarshal([]byte(text), &after) != nil {
		return invalid
	}
	if isAction(item) && strings.TrimSpace(after.Task) == "" {
		return invalid
	}
	if before.Segments != nil {
		if after.Segments == nil {
			return invalid
		}
		previous := 0.0
		for _, span := range after.Segments {
			if !span.valid(duration) || *span.Start < previous || strings.TrimSpace(span.Description) == "" {
				return invalid
			}
			previous = *span.Start
		}
	}
	if before.Objects == nil {
		return nil
	}
	if after.Objects == nil {
		return invalid
	}
	ids := make(map[string]bool)
	categories := make(map[string]bool)
	for _, group := range after.Objects {
		name := strings.TrimSpace(group.Category)
		if name == "" || categories[name] || len(group.Instances) == 0 {
			return invalid
		}
		categories[name] = true
		for _, obj := range group.Instances {
			if ids[obj.ID] || !reviewedObjectID.MatchString(obj.ID) || strings.TrimSpace(obj.Name) == "" || strings.TrimSpace(obj.Description) == "" || len(obj.Interactions) == 0 {
				return invalid
			}
			ids[obj.ID] = true
			for _, span := range obj.Interactions {
				if !span.valid(duration) || strings.TrimSpace(span.Evidence) == "" || !slices.Contains([]string{"left_arm", "right_arm", "both_arms", "unknown"}, span.Arm) {
					return invalid
				}
			}
		}
	}
	return nil
}

// CommitReview 在幂等回执事务中发布新版本，拒绝删除后继续写入。
func (s *DatasetService) CommitReview(ctx context.Context, input PreparedReview) (string, error) {
	if err := s.CheckWorkflowBinding(ctx, input.source, input.snapshot); err != nil {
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
			var value reviewValue
			if strings.TrimSpace(entry.Text) == "" || json.Unmarshal([]byte(entry.Text), &value) == nil && (value.Objects != nil && len(value.Objects) == 0 || value.Segments != nil && len(value.Segments) == 0) {
				inspect = true
			}
		}
		if inspect {
			result.Inspect = append(result.Inspect, sample.Episode.Index)
		}
	}
	return result, nil
}
