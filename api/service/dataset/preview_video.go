// 本文件为共享控制台切出单个 Episode 的视频，不提供源对象访问地址。
package dataset

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// parallelPreviewVideos 限制同一服务同时读取和解码的源视频数量。
const parallelPreviewVideos = 2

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
	if selection.Episode < 0 || selection.Episode >= maxSamples || !cameraKey.MatchString(selection.Camera) || len(selection.Revision) != 64 {
		return nil, domain.Problem("INVALID_INPUT", "", "请选择有效的 Episode、机位及索引修订")
	}
	select {
	case s.videoSlots <- struct{}{}:
		defer func() { <-s.videoSlots }()
	default:
		return nil, domain.Problem("VIDEO_BUSY", "", "当前视频读取较多，请稍后重试")
	}
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	item, err := s.repository.Dataset(read, identity.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if err := item.RequireReadable(); err != nil {
		return nil, err
	}
	members, err := s.registeredMembers(read, identity.WorkspaceID, item)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(members, func(sample Sample) bool {
		return sample.Episode.Index == int64(selection.Episode)
	})
	if index < 0 || members[index].Revision != selection.Revision {
		return nil, previewRevisionChanged()
	}
	input := episodeInput{account: identity.WorkspaceID, location: item.Location, sample: members[index]}
	clip, err := readPreviewClip(read, s.storage, input, selection.Camera)
	if err != nil {
		return nil, err
	}
	// 解码期间的换绑或重新发布不能继续使用之前的读取位置。
	current, err := s.repository.Dataset(read, identity.WorkspaceID, id)
	if err != nil {
		return nil, err
	}
	if current.Location != item.Location || current.PublishedSnapshotID != item.PublishedSnapshotID {
		return nil, previewRevisionChanged()
	}
	return clip, nil
}

// previewRevisionChanged 提示用户刷新目录，不返回旧位置或索引正文。
func previewRevisionChanged() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "录制索引或存储目录已变化，请刷新录制列表")
}

// readPreviewClip 只下载选中机位的固定分片，返回前复查索引与分片修订。
func readPreviewClip(ctx context.Context, storage recordingEvidenceReader, input episodeInput, key string) ([]byte, error) {
	segment := slices.IndexFunc(input.sample.Episode.Cameras, func(camera CameraSegment) bool {
		return camera.Key == key
	})
	source := slices.IndexFunc(input.sample.Source.Cameras, func(camera cameraSource) bool {
		return camera.Key == key
	})
	if segment < 0 || source < 0 {
		return nil, domain.Problem("NOT_FOUND", "camera_key", "该 Episode 没有这个机位")
	}
	camera := input.sample.Episode.Cameras[segment]
	if err := validateClipWindow(camera); err != nil {
		return nil, err
	}
	object := input.sample.Source.Cameras[source].Object
	if object.Size > maxVideoBytes {
		return nil, domain.Problem("VIDEO_TOO_LARGE", "camera_key", "相机原始视频分片超过 128 MiB，无法预览")
	}
	body, err := storage.ReadSmall(ctx, input.account, input.location, object, maxVideoBytes)
	if err != nil {
		return nil, err
	}
	clip, err := extractEpisodeClip(ctx, body, camera)
	if err != nil {
		return nil, err
	}
	if err := verifySample(ctx, storage, input.account, input.location, input.sample); err != nil {
		return nil, err
	}
	return clip, nil
}
