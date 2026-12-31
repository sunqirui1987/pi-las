// 本文件将设备封存的录制登记为共享数据集。
package dataset

import (
	"context"
	"slices"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// RegisterCapture 将经采集服务授权的封存录制登记为共享引用，绝不复制或改写采样内容。
func (s *DatasetService) RegisterCapture(ctx context.Context, id, name, format string, origin Provenance, duration *int64) (string, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return "", err
	}
	if !validDatasetName(name) || (format != "LEROBOT_V3" && format != "JSONL" && format != "ROS2_CDR") {
		return "", domain.Problem("INVALID_INPUT", "name", "请核对采集原件与登记名称")
	}
	count := 1
	item := Dataset{
		ID:          domain.ID("ds_"),
		Source:      SourceCapture,
		Name:        name,
		Format:      format,
		RecordingID: &id,
		Episodes:    &count,
		Provenance:  origin,
		DurationNS:  duration,
	}
	if err := s.repository.InsertDataset(ctx, actor.WorkspaceID, item); err != nil {
		return "", err
	}
	return item.ID, nil
}

// InputLocation 将托管数据集的共享编号映射到内部读取位置，登记本身不存虚构的云目录。
func (item Dataset) InputLocation() storage.Location {
	if item.Source == SourceCapture && item.Format == "LEROBOT_V3" {
		return storage.CaptureLocation(item.ID)
	}
	return item.Location
}

// objects 只在服务端解析托管位置，云目录登记仍须通过云端授权与修订检查。
func (s *DatasetService) objects(ctx context.Context, workspace string, location storage.Location) ([]storage.Object, error) {
	if id, ok := location.CaptureDataset(); ok {
		return s.recordings.SharedFiles(ctx, workspace, id)
	}
	return directory.List(ctx, s.storage, workspace, location)
}

// ReadSmall 复用同一 LeRobot 读取器，按实际来源核对对象修订。
func (s *DatasetService) ReadSmall(ctx context.Context, workspace string, location storage.Location, object storage.Object, limit int64) ([]byte, error) {
	if id, ok := location.CaptureDataset(); ok {
		return s.recordings.SharedFile(ctx, workspace, id, object, limit)
	}
	return s.storage.ReadSmall(ctx, workspace, location, object, limit)
}

// verifyObject 在视频解码后重新确认共享登记仍有效、对象未变化。
func (s *DatasetService) verifyObject(ctx context.Context, workspace string, location storage.Location, object storage.Object) error {
	if id, ok := location.CaptureDataset(); ok {
		objects, err := s.recordings.SharedFiles(ctx, workspace, id)
		if err != nil {
			return err
		}
		if !slices.Contains(objects, object) {
			return previewRevisionChanged()
		}
		return nil
	}
	return s.storage.Verify(ctx, workspace, location, object)
}
