// 本文件分离控制台的机位直链、托管视频和工作流的单 Episode 裁剪。
package dataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/media"
)

// parallelPreviewVideos 限制同一服务同时读取和解码的源视频数量。
const parallelPreviewVideos = 2

// maxVideoBytes 限制读取的源视频分片大小。
const maxVideoBytes = lerobot.MaxVideoBytes

// VideoSelection 只描述索引中的机位和修订，对象位置始终由服务端确定。
type VideoSelection struct {
	Episode  int
	Camera   string
	Revision string
	// WindowStart 和 WindowEnd 只从服务端固定的执行计划传入，单位为秒。
	WindowStart float64
	WindowEnd   float64
}

// acquireVideoSlot 在读取视频前限流，等待期间不持有数据库事务或源视频。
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

// VideoPlayback 仅用于控制台响应。普通录制返回完整分片的短期地址，托管文件单独交付正文。
type VideoPlayback struct {
	URL       string  `json:"play_url"`
	ExpiresAt int64   `json:"expires_at"`
	From      float64 `json:"from_seconds"`
	To        float64 `json:"to_seconds"`
	MP4       []byte  `json:"-"`
}

// PreviewVideo 只允许成员按已登记的机位请求播放，不接受自选对象或时间窗。
func (s *DatasetService) PreviewVideo(ctx context.Context, id string, selection VideoSelection) (VideoPlayback, error) {
	if selection.WindowStart != 0 || selection.WindowEnd != 0 {
		return VideoPlayback{}, media.InvalidVideo()
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	resolved, camera, err := s.resolveCamera(read, id, selection)
	if err != nil {
		return VideoPlayback{}, err
	}
	files := resolved.sample.files
	var playback VideoPlayback
	_, capture := resolved.location.CaptureDataset()
	if capture || resolved.location.Artifact != "" {
		// 采集和转换均由平台编码单条 MP4，必须按登记摘要读回，不能向浏览器签发结果根地址。
		if camera.From != 0 {
			return VideoPlayback{}, media.InvalidVideo()
		}
		if err := s.acquireVideoSlot(read, false); err != nil {
			return VideoPlayback{}, err
		}
		defer func() {
			<-s.videoSlots
		}()
		playback.MP4, err = files.ReadSmall(read, files.workspace, resolved.location, camera.Object, maxVideoBytes)
	} else {
		// 直链允许查看完整分片。秒数只用于播放器定位，工作流仍单独裁剪。
		if camera.From < 0 || camera.To <= camera.From || camera.To > 86400 {
			return VideoPlayback{}, media.InvalidVideo()
		}
		playback.From = camera.From
		playback.To = camera.To
		playback.URL, playback.ExpiresAt, err = s.storage.PlaybackURL(read, files.workspace, resolved.location, camera.Object)
	}
	if err != nil {
		return VideoPlayback{}, err
	}
	if err := s.checkVideoBinding(read, id, resolved); err != nil {
		return VideoPlayback{}, err
	}
	return playback, nil
}

// WorkflowClip 在同一预算内等待名额并裁剪，绝不将控制台的整段直链提供给模型。
func (s *DatasetService) WorkflowClip(ctx context.Context, id string, selection VideoSelection) ([]byte, error) {
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if err := s.acquireVideoSlot(read, true); err != nil {
		return nil, err
	}
	defer func() {
		<-s.videoSlots
	}()
	resolved, camera, err := s.resolveCamera(read, id, selection)
	if err != nil {
		return nil, err
	}
	if selection.WindowEnd != 0 {
		if selection.WindowStart < 0 || selection.WindowEnd > camera.To-camera.From || selection.WindowStart >= selection.WindowEnd {
			return nil, media.InvalidVideo()
		}
		camera.To = min(camera.To, camera.From+selection.WindowEnd)
		camera.From += selection.WindowStart
	}
	files := resolved.sample.files
	if err := media.ValidateClipWindow(camera); err != nil {
		return nil, err
	}
	object := camera.Object
	if object.Size > maxVideoBytes {
		return nil, domain.Problem("VIDEO_TOO_LARGE", "camera_key", "相机原始视频分片超过 128 MiB，无法裁剪")
	}
	body, err := files.ReadSmall(read, files.workspace, resolved.location, object, maxVideoBytes)
	if err != nil {
		return nil, err
	}
	clip, err := media.ExtractEpisodeClip(read, body, camera)
	if err != nil {
		return nil, err
	}
	if err := files.verify(read, resolved.sample.Objects); err != nil {
		return nil, err
	}
	if err := s.checkVideoBinding(read, id, resolved); err != nil {
		return nil, err
	}
	return clip, nil
}

// resolveCamera 服务端按工作台、快照修订与机位定位实际源视频。
func (s *DatasetService) resolveCamera(ctx context.Context, id string, selection VideoSelection) (resolvedEpisode, lerobot.CameraSegment, error) {
	identity, err := auth.RequireMember(ctx)
	if err != nil {
		return resolvedEpisode{}, lerobot.CameraSegment{}, err
	}
	if selection.Episode < 0 || selection.Episode >= lerobot.MaxEpisodes || !lerobot.ValidCameraKey(selection.Camera) || len(selection.Revision) != 64 {
		return resolvedEpisode{}, lerobot.CameraSegment{}, domain.Problem("INVALID_INPUT", "", "请选择有效的 Episode、机位及索引修订")
	}
	resolved, err := s.resolveEpisode(ctx, identity.WorkspaceID, id, selection.Episode, selection.Revision)
	if err != nil {
		return resolvedEpisode{}, lerobot.CameraSegment{}, err
	}
	for _, camera := range resolved.sample.Episode.Cameras {
		if camera.Key == selection.Camera {
			return resolved, camera, nil
		}
	}
	return resolvedEpisode{}, lerobot.CameraSegment{}, domain.Problem("NOT_FOUND", "camera_key", "该 Episode 没有这个机位")
}

// checkVideoBinding 阻止在读取或签名期间被删除、换绑的登记继续交付。
func (s *DatasetService) checkVideoBinding(ctx context.Context, id string, resolved resolvedEpisode) error {
	current, err := s.repository.Dataset(ctx, resolved.sample.files.workspace, id)
	if err != nil {
		return err
	}
	if current.InputLocation() != resolved.binding {
		return previewRevisionChanged()
	}
	return nil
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
