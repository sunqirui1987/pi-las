// 本文件按共享登记解析指定修订的 Episode，视频与轨迹共用同一份权限和来源校验。
package dataset

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// resolvedEpisode 分开保存当前登记和实际媒体来源，工作流合并后允许两者不同。
type resolvedEpisode struct {
	binding  storage.Location
	location storage.Location
	sample   recordingSample
}

// resolveEpisode 校验当前工作台、已发布的样本范围和传入修订，不接收客户端提供的目录。
func (s *DatasetService) resolveEpisode(ctx context.Context, workspaceID, id string, episode int, revision string) (resolvedEpisode, error) {
	item, err := s.datasetWithSamples(ctx, workspaceID, id)
	if err != nil {
		return resolvedEpisode{}, err
	}
	if err := item.requireEpisodes(); err != nil {
		return resolvedEpisode{}, err
	}
	location := item.InputLocation()
	var samples []recordingSample
	if item.Result != nil {
		index := slices.IndexFunc(item.Result.Samples, func(sample PreviewSample) bool {
			return sample.Episode.Index == int64(episode) && sample.Revision == revision
		})
		if index < 0 {
			return resolvedEpisode{}, previewRevisionChanged()
		}
		if len(item.Result.Sources) > 0 {
			origin := item.Result.Samples[index].Origin
			if origin == nil {
				return resolvedEpisode{}, previewRevisionChanged()
			}
			location = item.Result.Sources[origin.SourceKey]
			if !location.Valid() {
				return resolvedEpisode{}, previewRevisionChanged()
			}
			episode = int(origin.Episode)
			samples, err = s.verifySources(ctx, workspaceID, *item.Result, origin.SourceKey)
		} else {
			samples, err = s.readRecordingSamples(ctx, workspaceID, location, "")
		}
	} else {
		samples, err = s.readRecordingSamples(ctx, workspaceID, location, item.Format)
	}
	if err != nil {
		return resolvedEpisode{}, err
	}
	index := slices.IndexFunc(samples, func(sample recordingSample) bool {
		return sample.Episode.Index == int64(episode)
	})
	if index < 0 || samples[index].Revision != revision {
		return resolvedEpisode{}, previewRevisionChanged()
	}
	return resolvedEpisode{binding: item.InputLocation(), location: location, sample: samples[index]}, nil
}

// Trajectory 是当前 Episode 一个有界帧窗口的状态与动作。
type Trajectory = lerobot.Trajectory

// PreviewTrajectory 在已授权的采集文件中按帧取值，不依赖原始传输分片。
func (s *DatasetService) PreviewTrajectory(ctx context.Context, id string, episode int, revision string, start int) (Trajectory, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Trajectory{}, err
	}
	if episode < 0 || episode >= lerobot.MaxEpisodes || len(revision) != 64 || start < 0 {
		return Trajectory{}, domain.Problem("INVALID_INPUT", "start", "请核对 Episode、修订和起始帧")
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	select {
	case s.trajectorySlots <- struct{}{}:
		defer func() {
			<-s.trajectorySlots
		}()
	case <-read.Done():
		return Trajectory{}, read.Err()
	}
	resolved, err := s.resolveEpisode(read, actor.WorkspaceID, id, episode, revision)
	if err != nil {
		return Trajectory{}, err
	}
	sample := resolved.sample
	if start >= int(sample.Episode.Length) || sample.Episode.TrajectoryWindow == 0 {
		return Trajectory{}, domain.Problem("INVALID_INPUT", "start", "当前 Episode 没有对应的轨迹帧")
	}
	trajectory, err := sample.ReadTrajectory(read, sample.files, actor.WorkspaceID, resolved.location, start)
	if err != nil {
		return Trajectory{}, err
	}
	if err := sample.files.verify(read, sample.Objects); err != nil {
		return Trajectory{}, err
	}
	current, err := s.repository.Dataset(read, actor.WorkspaceID, id)
	if err != nil {
		return Trajectory{}, err
	}
	if current.InputLocation() != resolved.binding {
		return Trajectory{}, previewRevisionChanged()
	}
	return trajectory, nil
}
