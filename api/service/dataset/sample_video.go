// 本文件在预检和派发前限制 LAS 示例可读取的单对象短片，不对外暴露读取地址。
package dataset

import (
	"context"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// SampleVideo 从实时索引选出经过发布指纹校验的完整八秒短片。
func SampleVideo(sample PreviewSample, key string) (storage.Object, error) {
	for _, camera := range sample.Episode.Cameras {
		if camera.Key != key || key != storage.SampleFrontCamera || camera.From != 0 || camera.To != 8 {
			continue
		}
		if _, ok := storage.SampleVideoPath(camera.Object); ok {
			return camera.Object, nil
		}
	}
	return storage.Object{}, domain.Problem("INVALID_INPUT", "camera", "请选择 SO-101 公开样例的 8 秒片段和正面机位")
}

// SampleVideoURL 按原成员、数据集和录制修订重新解析对象，拒绝窗口切片与任意来源。
func (s *DatasetService) SampleVideoURL(ctx context.Context, id string, selection VideoSelection) (string, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return "", err
	}
	if selection.Episode < 0 || selection.WindowStart != 0 || selection.WindowEnd != 0 {
		return "", storage.NoReadRoute()
	}
	resolved, err := s.resolveEpisode(ctx, actor.WorkspaceID, id, selection.Episode, selection.Revision)
	if err != nil {
		return "", err
	}
	object, err := SampleVideo(resolved.sample.preview(), selection.Camera)
	if err != nil {
		return "", err
	}
	return s.storage.SampleVideoURL(ctx, actor.WorkspaceID, resolved.location, object)
}
