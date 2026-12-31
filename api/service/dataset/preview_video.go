// 本文件为共享控制台切出单个 Episode 的视频，不提供源对象访问地址。
package dataset

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/media"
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
	// WaitForSlot 仅供后台任务在读取预算内等待解码名额，控制台预览保持快速返回。
	WaitForSlot bool
	// WindowStart 和 WindowEnd 只从服务端固定的执行计划传入，单位为秒。
	WindowStart float64
	WindowEnd   float64
}

// acquireVideoSlot 在读取索引前限流，等待期间不持有数据库事务或源视频。
func (s *DatasetService) acquireVideoSlot(ctx context.Context, wait bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.videoSlots <- struct{}{}:
		return nil
	default:
		if !wait {
			return domain.Problem("VIDEO_BUSY", "", "当前视频读取较多，请稍后重试")
		}
	}
	logging.FromContext(ctx).InfoContext(ctx, "workflow.clip_waiting")
	select {
	case s.videoSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return logging.Diagnose(ctx.Err(), logging.Failure{
			Component: "dataset",
			Operation: "wait_video_slot",
			Reason:    logging.NetworkReason(ctx.Err()),
		})
	}
}

// PreviewVideo 按共享范围和现行授权生成所选 MP4；修订失效时要求刷新。
func (s *DatasetService) PreviewVideo(ctx context.Context, id string, selection VideoSelection) ([]byte, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	if selection.Episode < 0 || selection.Episode >= lerobot.MaxEpisodes || !lerobot.ValidCameraKey(selection.Camera) || len(selection.Revision) != 64 {
		return nil, domain.Problem("INVALID_INPUT", "", "请选择有效的 Episode、机位及索引修订")
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if err := s.acquireVideoSlot(read, selection.WaitForSlot); err != nil {
		return nil, err
	}
	defer func() {
		<-s.videoSlots
	}()
	resolved, err := s.resolveEpisode(read, identity.WorkspaceID, id, selection.Episode, selection.Revision)
	if err != nil {
		return nil, err
	}
	clip, err := s.readPreviewClip(read, identity.WorkspaceID, resolved.location, resolved.sample, selection)
	if err != nil {
		return nil, err
	}
	// 解码期间的换绑不能继续使用之前的读取位置。
	current, err := s.repository.Dataset(read, identity.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if current.InputLocation() != resolved.binding {
		return nil, previewRevisionChanged()
	}
	return clip, nil
}

// readPreviewClip 只下载选中机位的固定分片，返回前复查索引与分片修订。
func (s *DatasetService) readPreviewClip(ctx context.Context, workspaceID string, location storage.Location, sample recordingSample, selection VideoSelection) ([]byte, error) {
	segment := slices.IndexFunc(sample.Episode.Cameras, func(camera lerobot.CameraSegment) bool {
		return camera.Key == selection.Camera
	})
	if segment < 0 {
		return nil, domain.Problem("NOT_FOUND", "camera_key", "该 Episode 没有这个机位")
	}
	camera := sample.Episode.Cameras[segment]
	if selection.WindowEnd != 0 {
		if !selection.WaitForSlot || selection.WindowStart < 0 || selection.WindowEnd > camera.To-camera.From || selection.WindowStart >= selection.WindowEnd {
			return nil, media.InvalidVideo()
		}
		camera.To = min(camera.To, camera.From+selection.WindowEnd)
		camera.From += selection.WindowStart
	}
	// 网关生成的 MP4 只包含当前 Episode，控制台可原样播放完整文件，无需二次裁剪。
	_, managed := location.CaptureDataset()
	if managed && !selection.WaitForSlot && selection.WindowEnd == 0 && camera.From == 0 {
		return s.ReadSmall(ctx, workspaceID, location, camera.Object, maxVideoBytes)
	}
	if err := media.ValidateClipWindow(camera); err != nil {
		return nil, err
	}
	object := camera.Object
	if object.Size > maxVideoBytes {
		return nil, domain.Problem("VIDEO_TOO_LARGE", "camera_key", "相机原始视频分片超过 128 MiB，无法预览")
	}
	body, err := s.ReadSmall(ctx, workspaceID, location, object, maxVideoBytes)
	if err != nil {
		return nil, err
	}
	clip, err := media.ExtractEpisodeClip(ctx, body, camera)
	if err != nil {
		return nil, err
	}
	for _, object := range sample.Objects {
		if err := s.verifyObject(ctx, workspaceID, location, object); err != nil {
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
		if camera.From < 0 || camera.To <= camera.From || camera.To > 86400 {
			return "", 0, media.InvalidVideo()
		}
		return camera.Key, camera.To - camera.From, nil
	}
	return "", 0, domain.Problem("INVALID_INPUT", "camera", "当前 Episode 缺少所选机位")
}
