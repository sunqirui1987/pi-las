// 本文件从当前共享登记生成可复核的训练描述与按需分片，不接受客户端对象路径。
package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TrainingProfile 只返回训练所需的原始特征声明，不推断控制单位。
type TrainingProfile struct {
	DepthUnits   map[string]string `json:"depth_units,omitempty"`
	StateUnits   []string          `json:"state_units,omitempty"`
	ActionUnits  []string          `json:"action_units,omitempty"`
	CameraShapes [][]int           `json:"camera_shapes"`
	Robot        string            `json:"robot"`
	FPS          float64           `json:"fps"`
	Cameras      []string          `json:"cameras"`
	State        []string          `json:"state"`
	Action       []string          `json:"action"`
}

// TrainingInput 内部保留绑定用于事务复核，仅把摘要、帧数和特征交给接入计划。
type TrainingInput struct {
	MissingTask  bool
	ExportIssues []string
	Layouts      []string
	Labels       string
	Evidence     []TrainingEvidence
	Oversize     bool
	IsResult     bool
	DisplayName  string
	Binding      InputRevision
	Samples      []string
	Profile      TrainingProfile
	Mixed        bool
	Revision     string
	Lengths      []int64
	Bytes        int64
}

// trainingRevision 按交付顺序绑定所有来源。SDK 从逐条标注重建同一摘要。
func trainingRevision(binding InputRevision) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(binding.Revisions, "\n"))))
}

// TrainingInput 仅检查标准索引和授权，轨迹正文在 SDK 请求分片时读取。
func (s *DatasetService) TrainingInput(ctx context.Context, id string) (TrainingInput, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return TrainingInput{}, err
	}
	return s.trainingIndex(ctx, actor, id, nil, "")
}

// trainingIndex 统一解析原始登记和多来源快照，不在预检时遍历下载媒体或轨迹。
func (s *DatasetService) trainingIndex(ctx context.Context, actor auth.Identity, id string, index *TrainingIndex, labels string) (TrainingInput, error) {
	item, err := s.samplesForLabels(ctx, actor.WorkspaceID, id, labels)
	if err != nil {
		return TrainingInput{}, err
	}
	if err := item.requireEpisodes(); err != nil {
		return TrainingInput{}, err
	}
	input := TrainingInput{DisplayName: item.DisplayName, IsResult: item.IsResult}
	if input.DisplayName == "" {
		input.DisplayName = item.Name
	}
	snapshot := ResultSnapshot{Location: item.InputLocation()}
	if item.Result != nil {
		snapshot = *item.Result
	}
	sources := snapshot.Sources
	if len(sources) == 0 {
		sources = map[string]storage.Location{"": snapshot.Location}
	}
	if index != nil {
		index.location = snapshot.Location
		index.sources = snapshot.Sources
	}
	facts := make(map[string]TrainingEvidence)
	layouts := make(map[string]string)
	total := 0
	for i, key := range slices.Sorted(maps.Keys(sources)) {
		records, err := s.readRecordingSamples(ctx, actor.WorkspaceID, sources[key], "")
		if err != nil {
			return TrainingInput{}, err
		}
		if item.Result == nil {
			for _, record := range records {
				snapshot.Samples = append(snapshot.Samples, record.preview())
			}
		}
		samples := snapshot.sourceSamples(key)
		total += len(records)
		if len(records) == 0 || len(records) != len(samples) {
			return TrainingInput{}, previewRevisionChanged()
		}
		seen := make(map[string]bool)
		for j, record := range records {
			if record.ID != samples[j].ID || record.Revision != samples[j].Revision {
				return TrainingInput{}, previewRevisionChanged()
			}
			if index != nil {
				index.add(key, record, samples[j])
			}
			for _, obj := range record.Objects {
				if !seen[obj.Key] {
					seen[obj.Key] = true
					input.Bytes += obj.Size
					input.Oversize = input.Oversize || obj.Size > maxVideoBytes
				}
			}
		}
		first := records[0]
		state, action, err := first.TrainingAxes()
		if err != nil {
			return TrainingInput{}, err
		}
		profile := TrainingProfile{
			Robot:   first.Robot,
			FPS:     first.Episode.FPS,
			State:   state,
			Action:  action,
			Cameras: []string{},
		}
		profile.StateUnits, profile.ActionUnits = first.TrainingUnits()
		for _, cam := range first.Episode.Cameras {
			if cam.DepthUnit != "" {
				if profile.DepthUnits == nil {
					profile.DepthUnits = make(map[string]string)
				}
				profile.DepthUnits[cam.Key] = cam.DepthUnit
			}
			profile.Cameras = append(profile.Cameras, cam.Key)
			profile.CameraShapes = append(profile.CameraShapes, first.CameraShape(cam.Key))
		}
		for _, issue := range profile.exportIssues() {
			if !slices.Contains(input.ExportIssues, issue) {
				input.ExportIssues = append(input.ExportIssues, issue)
			}
		}
		// 只对每个物理来源计算一次布局，结果集中的每条示范继承自己的来源。
		columns, err := first.ExportColumns()
		if err != nil {
			return TrainingInput{}, err
		}
		layout, err := json.Marshal(struct {
			TrainingProfile
			Columns json.RawMessage `json:"columns,omitempty"`
		}{TrainingProfile: profile, Columns: columns})
		if err != nil {
			return TrainingInput{}, err
		}
		signature := fmt.Sprintf("%x", sha256.Sum256(layout))
		for _, sample := range samples {
			layouts[sample.ID] = signature
			facts[sample.ID] = trainingEvidence(sample, profile)
			if slices.Contains(sample.Episode.Tasks, "未提供任务") {
				input.MissingTask = true
			}
		}
		if i == 0 {
			input.Profile = profile
		} else if !profile.Matches(input.Profile) {
			input.Mixed = true
		}
	}
	if total != len(snapshot.Samples) || total == 0 {
		return TrainingInput{}, previewRevisionChanged()
	}
	input.Labels, err = labelRevision(snapshot.Samples)
	if err != nil {
		return TrainingInput{}, err
	}
	input.Binding = FreezeInput(id, snapshot)
	input.Revision = trainingRevision(input.Binding)
	for _, sample := range snapshot.Samples {
		input.Layouts = append(input.Layouts, layouts[sample.ID])
		input.Evidence = append(input.Evidence, facts[sample.ID])
		input.Lengths = append(input.Lengths, sample.Episode.Length)
		input.Samples = append(input.Samples, sample.ID)
		if index != nil {
			row := index.rows[sample.ID]
			row.ReviewRequired = facts[sample.ID].ReviewRequired
			index.Episodes = append(index.Episodes, row)
		}
	}
	return input, nil
}

// Matches 拒绝将机型、时钟、视角或有序控制轴不同的轨迹直接组批。
func (p TrainingProfile) Matches(other TrainingProfile) bool {
	return maps.Equal(p.DepthUnits, other.DepthUnits) && p.Robot == other.Robot && p.FPS == other.FPS &&
		slices.Equal(p.Cameras, other.Cameras) &&
		slices.EqualFunc(p.CameraShapes, other.CameraShapes, slices.Equal[[]int]) &&
		slices.Equal(p.StateUnits, other.StateUnits) && slices.Equal(p.ActionUnits, other.ActionUnits) &&
		slices.Equal(p.State, other.State) &&
		slices.Equal(p.Action, other.Action)
}
