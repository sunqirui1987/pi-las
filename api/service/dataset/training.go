// 本文件从当前共享登记生成可复核的训练描述与按需分片，不接受客户端对象路径。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// TrainingProfile 只返回训练所需的原始特征声明，不推断控制单位。
type TrainingProfile struct {
	Robot   string   `json:"robot"`
	FPS     float64  `json:"fps"`
	Cameras []string `json:"cameras"`
	State   []string `json:"state"`
	Action  []string `json:"action"`
}

// TrainingInput 内部保留绑定用于事务复核，仅把摘要、帧数和特征交给接入计划。
type TrainingInput struct {
	Labels      string
	Evidence    []TrainingEvidence
	Oversize    bool
	IsResult    bool
	DisplayName string
	Binding     InputRevision
	Samples     []string
	Profile     TrainingProfile
	Mixed       bool
	Revision    string
	Lengths     []int64
	Bytes       int64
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
	return s.trainingIndex(ctx, actor, id, nil)
}

// trainingIndex 统一解析原始登记和多来源快照，不在预检时遍历下载媒体或轨迹。
func (s *DatasetService) trainingIndex(ctx context.Context, actor auth.Identity, id string, index *TrainingIndex) (TrainingInput, error) {
	item, err := s.repository.Dataset(ctx, actor.WorkspaceID, id)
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
		for _, cam := range first.Episode.Cameras {
			profile.Cameras = append(profile.Cameras, cam.Key)
		}
		for _, sample := range samples {
			facts[sample.ID] = trainingEvidence(sample, profile)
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
		input.Evidence = append(input.Evidence, facts[sample.ID])
		input.Lengths = append(input.Lengths, sample.Episode.Length)
		input.Samples = append(input.Samples, sample.ID)
		if index != nil {
			index.Episodes = append(index.Episodes, index.rows[sample.ID])
		}
	}
	return input, nil
}

// Matches 拒绝将机型、时钟、视角或有序控制轴不同的轨迹直接组批。
func (p TrainingProfile) Matches(other TrainingProfile) bool {
	return p.Robot == other.Robot && p.FPS == other.FPS &&
		slices.Equal(p.Cameras, other.Cameras) &&
		slices.Equal(p.State, other.State) &&
		slices.Equal(p.Action, other.Action)
}
