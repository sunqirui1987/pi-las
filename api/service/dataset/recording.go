// 本文件读取 LeRobot 索引并生成 Episode 身份和修订，供预览与工作流复用。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// readTimeout 限制索引读取及视频解码的时间。
const readTimeout = 30 * time.Second

// recordingSample 为 LeRobot 索引附上平台预览使用的身份与修订。
type recordingSample struct {
	files    *recordingFiles
	ID       string
	Revision string
	// Record 保存解析出的 Episode 与对象引用。
	lerobot.Record
}

// readRecordingSamples 按当前授权读取完整索引，并生成有序的 Episode 样本。
func (s *DatasetService) readRecordingSamples(ctx context.Context, workspaceID string, location storage.Location, expected string) ([]recordingSample, error) {
	files, err := s.openRecording(ctx, workspaceID, location, expected)
	if err != nil {
		return nil, err
	}
	// 只在实时列举的普通录制根复用索引，托管文件仍按登记摘要读取。
	var reader lerobot.ObjectReader = files
	if _, capture := location.CaptureDataset(); !capture && location.Artifact == "" {
		reader = &indexReader{files: files}
	}
	records, err := lerobot.Scan(ctx, reader, workspaceID, location, files.objects)
	if err != nil {
		return nil, err
	}
	samples := make([]recordingSample, 0, len(records))
	for _, record := range records {
		sample := sampleFor(location, record)
		sample.files = files
		samples = append(samples, sample)
	}
	return samples, nil
}

// sampleFor 以标准目录、产物和 Episode 编号生成标识；对象变化只影响修订摘要。
func sampleFor(location storage.Location, record lerobot.Record) recordingSample {
	identity := fmt.Sprintf("%q/%q/%q/%q/%d", location.ConnectionID, location.Bucket, location.Prefix, location.Artifact, record.Episode.Index)
	revision := identity
	for _, part := range record.Objects {
		revision += fmt.Sprintf("/%q/%q/%d/%d", part.Key, part.Hash, part.PutTime, part.Size)
	}
	return recordingSample{
		Record:   record,
		ID:       fmt.Sprintf("sample_%x", sha256.Sum256([]byte(identity))),
		Revision: fmt.Sprintf("%x", sha256.Sum256([]byte(revision))),
	}
}

// previewRevisionChanged 提示用户刷新目录，不返回旧位置或索引正文。
func previewRevisionChanged() error {
	return domain.Problem("INPUT_REVISION_CHANGED", "input_revision", "录制索引或存储目录已变化，请刷新录制列表")
}
