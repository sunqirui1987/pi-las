// 本文件在请求内将不同录制来源投影为只读 LeRobot 目录，不缓存授权或跨请求保存转换文件。
package dataset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/directory"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// recordingFiles 固定本次读取的授权根。云端标准目录和采集封存直接读取，转换结果仅在内存中使用。
type recordingFiles struct {
	service   *DatasetService
	workspace string
	location  storage.Location
	objects   []storage.Object
	originals []storage.Object
	generated map[string][]byte
}

// openRecording 仅对原生容器执行转换。已发布结果按其固定来源重新读取，调用方还需校验样本修订。
func (s *DatasetService) openRecording(ctx context.Context, workspace string, location storage.Location, expected string) (*recordingFiles, error) {
	objects, err := s.objects(ctx, workspace, location)
	if err != nil {
		return nil, err
	}
	files := &recordingFiles{service: s, workspace: workspace, location: location, objects: objects}
	for _, object := range objects {
		if object.Key == location.Prefix+"meta/info.json" {
			if expected != "" && expected != leRobotFormat {
				return nil, previewRevisionChanged()
			}
			return files, nil
		}
	}
	if _, managed := location.CaptureDataset(); managed || expected == leRobotFormat {
		return nil, previewRevisionChanged()
	}
	select {
	case s.conversionSlots <- struct{}{}:
		defer func() {
			<-s.conversionSlots
		}()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	report, err := directory.Check(ctx, s.storage, workspace, location, objects)
	if err != nil {
		return nil, err
	}
	if expected != "" && expected != report.Format {
		return nil, previewRevisionChanged()
	}
	generated, err := formats.Convert(ctx, s.storage, workspace, location, report, objects)
	if err != nil {
		return nil, logging.DiagnoseIfMissing(err, logging.Failure{
			Component: "dataset",
			Operation: "convert_recording",
			Reason:    "conversion_failed",
		})
	}
	files.originals = objects
	files.generated = generated
	files.objects = nil
	// 修订同时覆盖原始目录和输出。即使两份录制转换出的帧相同，原件变化也使旧计划失效。
	for _, path := range slices.Sorted(maps.Keys(generated)) {
		body := generated[path]
		if len(body) > maxVideoBytes {
			return nil, domain.Problem("DATASET_LIMIT", "format", "转换后的单文件超过 128 MiB")
		}
		files.objects = append(files.objects, storage.Object{
			Key:  location.Prefix + path,
			Size: int64(len(body)),
			Hash: fmt.Sprintf("%s-%x", report.Revision, sha256.Sum256(body)),
		})
	}
	if err := files.verify(ctx, objects); err != nil {
		return nil, err
	}
	return files, nil
}

// ReadSmall 对转换文件只开放原工作台和本次生成的对象清单，不向云端请求生成路径。
func (f *recordingFiles) ReadSmall(ctx context.Context, workspace string, location storage.Location, object storage.Object, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if workspace != f.workspace || location != f.location {
		return nil, storage.NoReadRoute()
	}
	if f.generated == nil {
		return f.service.ReadSmall(ctx, workspace, location, object, limit)
	}
	if !slices.Contains(f.objects, object) || object.Size > limit {
		return nil, previewRevisionChanged()
	}
	return f.generated[strings.TrimPrefix(object.Key, location.Prefix)], nil
}

// verify 转换文件核对原件，其他录制只校验该 Episode 实际引用的对象。
func (f *recordingFiles) verify(ctx context.Context, objects []storage.Object) error {
	if f.generated != nil {
		objects = f.originals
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
