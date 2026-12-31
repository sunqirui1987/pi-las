// 本文件统一读取已授权的 LeRobot 目录，原始录制仅在后台任务中解码。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// recordingFiles 固定本次读取的授权根。云端标准目录和采集封存直接读取，内存文件仅用于提交前校验。
type recordingFiles struct {
	service   *DatasetService
	workspace string
	location  storage.Location
	objects   []storage.Object
	generated map[string][]byte
}

// openRecording 对所有消费者只开放已就绪的标准目录，禁止在读取路径重新转换。
func (s *DatasetService) openRecording(ctx context.Context, workspace string, location storage.Location, expected string) (*recordingFiles, error) {
	if expected != "" && expected != leRobotFormat {
		return nil, previewRevisionChanged()
	}
	files := &recordingFiles{service: s, workspace: workspace, location: location}
	var err error
	if location.Artifact != "" {
		if err = s.storage.AuthorizeRead(ctx, workspace, location.Original()); err != nil {
			return nil, err
		}
		files.objects, err = s.repository.ConversionFiles(ctx, workspace, location)
	} else {
		files.objects, err = s.objects(ctx, workspace, location)
	}
	if err != nil {
		return nil, err
	}
	return files, nil
}

// validateGenerated 只在转换任务内读取未发布的标准文件，完整复核索引和每一帧。
func validateGenerated(ctx context.Context, job ConversionJob, generated map[string][]byte) error {
	files := &recordingFiles{workspace: job.Workspace, location: job.Location, generated: generated}
	for _, path := range slices.Sorted(maps.Keys(generated)) {
		body := generated[path]
		if len(body) == 0 || len(body) > maxVideoBytes {
			return domain.Problem("DATASET_LIMIT", "format", "转换后文件为空或超过 128 MiB")
		}
		files.objects = append(files.objects, storage.Object{
			Key:  job.Location.Prefix + path,
			Size: int64(len(body)),
			Hash: fmt.Sprintf("%x", sha256.Sum256(body)),
		})
	}
	records, err := files.scan(ctx)
	if err != nil {
		return err
	}
	if len(records) != 1 {
		return domain.Problem("INVALID_INPUT", "format", "转换应生成一条完整录制")
	}
	return lerobot.ValidateFrames(ctx, files, job.Workspace, job.Location, records)
}

// ReadSmall 对转换文件只开放原工作台和本次生成的对象清单，按托管目录回读云端对象。
func (f *recordingFiles) ReadSmall(ctx context.Context, workspace string, location storage.Location, object storage.Object, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if workspace != f.workspace || location != f.location {
		return nil, storage.NoReadRoute()
	}
	if location.Artifact != "" {
		if object.Size > limit || !slices.Contains(f.objects, object) {
			return nil, previewRevisionChanged()
		}
		if err := f.service.storage.AuthorizeRead(ctx, workspace, location.Original()); err != nil {
			return nil, err
		}
		ref, err := f.service.repository.ConversionFile(ctx, workspace, location, object)
		if err != nil {
			return nil, err
		}
		return cloudfile.Read(ctx, f.service.writer, workspace, ref)
	}
	if f.generated == nil {
		return f.service.ReadSmall(ctx, workspace, location, object, limit)
	}
	if !slices.Contains(f.objects, object) || object.Size > limit {
		return nil, previewRevisionChanged()
	}
	return f.generated[strings.TrimPrefix(object.Key, location.Prefix)], nil
}

// verify 持久化文件复核来源授权，其他录制只校验该 Episode 实际引用的对象。
func (f *recordingFiles) verify(ctx context.Context, objects []storage.Object) error {
	if f.location.Artifact != "" {
		return f.service.storage.AuthorizeRead(ctx, f.workspace, f.location.Original())
	}
	for _, object := range objects {
		if err := f.service.verifyObject(ctx, f.workspace, f.location, object); err != nil {
			return err
		}
	}
	return nil
}

// scan 按同一套索引规则读取云端目录、采集封存和转换产物。
func (f *recordingFiles) scan(ctx context.Context) ([]lerobot.Record, error) {
	return lerobot.Scan(ctx, f, f.workspace, f.location, f.objects)
}
