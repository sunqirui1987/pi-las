// 本文件为共享控制台切出单个 Episode 的视频，不提供源对象访问地址。
package dataset

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// parallelPreviewVideos 限制同一服务同时读取和解码的源视频数量。
const parallelPreviewVideos = 2

// maxVideoBytes 限制读取的源视频分片大小。
const maxVideoBytes = 128 << 20

// VideoSelection 只描述索引中的机位和修订，对象位置始终由服务端确定。
type VideoSelection struct {
	Episode  int
	Camera   string
	Revision string
}

// PreviewVideo 按共享范围和现行授权生成所选 MP4；修订失效时要求刷新。
func (s *DatasetService) PreviewVideo(ctx context.Context, id string, selection VideoSelection) ([]byte, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return nil, err
	}
	if identity.Kind != auth.ConsoleSession || identity.WorkspaceID != domain.WorkspaceID || identity.Subject == "" {
		return nil, domain.Problem("FORBIDDEN", "", "视频预览只对共享工作台开放")
	}
	if selection.Episode < 0 || selection.Episode >= lerobot.MaxEpisodes || !lerobot.ValidCameraKey(selection.Camera) || len(selection.Revision) != 64 {
		return nil, domain.Problem("INVALID_INPUT", "", "请选择有效的 Episode、机位及索引修订")
	}
	select {
	case s.videoSlots <- struct{}{}:
		defer func() {
			<-s.videoSlots
		}()
	default:
		return nil, domain.Problem("VIDEO_BUSY", "", "当前视频读取较多，请稍后重试")
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	item, err := s.repository.Dataset(read, identity.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if err := item.requireReadable(); err != nil {
		return nil, err
	}
	if item.Result != nil && !slices.ContainsFunc(item.Result.Samples, func(sample PreviewSample) bool {
		return sample.Episode.Index == int64(selection.Episode) && sample.Revision == selection.Revision
	}) {
		return nil, previewRevisionChanged()
	}
	samples, err := s.readRecordingSamples(read, identity.WorkspaceID, item.Location)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(samples, func(sample recordingSample) bool {
		return sample.Episode.Index == int64(selection.Episode)
	})
	if index < 0 || samples[index].Revision != selection.Revision {
		return nil, previewRevisionChanged()
	}
	clip, err := s.readPreviewClip(read, identity.WorkspaceID, item.Location, samples[index], selection.Camera)
	if err != nil {
		return nil, err
	}
	// 解码期间的换绑不能继续使用之前的读取位置。
	current, err := s.repository.Dataset(read, identity.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if current.Location != item.Location {
		return nil, previewRevisionChanged()
	}
	return clip, nil
}

// readPreviewClip 只下载选中机位的固定分片，返回前复查索引与分片修订。
func (s *DatasetService) readPreviewClip(ctx context.Context, workspaceID string, location storage.Location, sample recordingSample, key string) ([]byte, error) {
	segment := slices.IndexFunc(sample.Episode.Cameras, func(camera lerobot.CameraSegment) bool {
		return camera.Key == key
	})
	if segment < 0 {
		return nil, domain.Problem("NOT_FOUND", "camera_key", "该 Episode 没有这个机位")
	}
	camera := sample.Episode.Cameras[segment]
	if err := validateClipWindow(camera); err != nil {
		return nil, err
	}
	object := camera.Object
	if object.Size > maxVideoBytes {
		return nil, domain.Problem("VIDEO_TOO_LARGE", "camera_key", "相机原始视频分片超过 128 MiB，无法预览")
	}
	body, err := s.storage.ReadSmall(ctx, workspaceID, location, object, maxVideoBytes)
	if err != nil {
		return nil, err
	}
	clip, err := extractEpisodeClip(ctx, body, camera)
	if err != nil {
		return nil, err
	}
	for _, object := range sample.Objects {
		if err := s.storage.Verify(ctx, workspaceID, location, object); err != nil {
			return nil, err
		}
	}
	return clip, nil
}

// WorkflowCamera 固定当前条目的单个机位及秒数；未选机位时使用索引首项。
func WorkflowCamera(sample PreviewSample, key string) (string, float64, error) {
	for _, camera := range sample.Episode.Cameras {
		if key != "" && camera.Key != key {
			continue
		}
		if err := validateClipWindow(camera); err != nil {
			return "", 0, err
		}
		return camera.Key, camera.To - camera.From, nil
	}
	return "", 0, domain.Problem("INVALID_INPUT", "camera", "当前 Episode 缺少所选机位")
}
