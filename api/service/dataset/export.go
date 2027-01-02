// 本文件将固定结果物化为独立 LeRobot 目录。逐对象校验，最后写清单，不在事务内访问云端。
package dataset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/delivery"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ResultWriter 描述结果根授权与按内容核验的写入能力。
type ResultWriter interface {
	// Store 在事务外按授权根读写文件。
	cloudfile.Store
	// CheckResultRoot 只复核结果连接授权，事务内锁定至提交。
	CheckResultRoot(context.Context, string, storage.Location) error
}

// ExportReceipt 返回本次交付统计。
type ExportReceipt = delivery.Receipt

// Targets 按控制台成员身份列出独立的结果根。
func (s *DatasetService) Targets(ctx context.Context) ([]storage.Location, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	return s.writer.Targets(ctx, actor.WorkspaceID)
}

// Export 从当前固定修订导出独立目录。目录由数据集 ID 与实际输入修订决定，不接受任意对象路径。
func (s *DatasetService) Export(ctx context.Context, id, connection string) (receipt ExportReceipt, err error) {
	return s.export(ctx, id, connection, nil)
}

// ExportPinned 后台恢复必须使用受理时的精确结果根。
func (s *DatasetService) ExportPinned(ctx context.Context, id string, target storage.Location) (ExportReceipt, error) {
	return s.export(ctx, id, target.ConnectionID, &target)
}

// export 共用同步交付与分区交付的逐文件核验和完成清单。
func (s *DatasetService) export(ctx context.Context, id, connection string, pinned *storage.Location) (receipt ExportReceipt, err error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return receipt, err
	}
	targets, err := s.Targets(ctx)
	if err != nil {
		return receipt, err
	}
	idx := slices.IndexFunc(targets, func(item storage.Location) bool { return item.ConnectionID == connection })
	if idx < 0 || pinned != nil && targets[idx] != *pinned {
		return receipt, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "请选择已启用的结果存储")
	}
	item, err := s.datasetWithSamples(ctx, actor.WorkspaceID, id)
	if err != nil {
		return receipt, err
	}
	if !storage.ValidKey(item.ID) || strings.Contains(item.ID, "/") {
		return receipt, domain.Problem("INVALID_INPUT", "dataset_id", "数据集编号无效")
	}
	snapshot, err := s.CaptureWorkflowInput(ctx, item.ID, nil)
	if err != nil {
		return receipt, err
	}
	bindings := []InputRevision{FreezeInput(item.ID, snapshot)}
	// 仅显式导出需要生成独立目录，原始登记也按内容修订隔离重试。
	root := targets[idx]
	digest := snapshot.ResultRevision
	if digest == "" {
		digest, err = labelRevision(snapshot.Samples)
		if err != nil {
			return receipt, err
		}
	}
	relative := storage.ExportPrefix + item.ID + "/" + digest + "/"
	d := delivery.Transfer{
		Root:      root,
		Workspace: actor.WorkspaceID,
		Relative:  relative,
		Writer:    s.writer,
		Receipt:   ExportReceipt{Bucket: root.Bucket, Prefix: root.Prefix + relative},
	}
	logger := logging.FromContext(ctx).With("dataset_id", item.ID, "connection_id", root.ConnectionID)
	defer func() {
		if err != nil {
			logger.With("verified_files", d.Receipt.Files).LogAttrs(ctx, slog.LevelWarn, "dataset.export_failed", logging.ErrorAttrs(err)...)
		}
	}()
	locations := snapshot.Sources
	if len(locations) == 0 {
		locations = map[string]storage.Location{"": snapshot.Location}
	}
	for _, location := range locations {
		if root.Bucket == location.Bucket && (strings.HasPrefix(d.Receipt.Prefix, location.Prefix) || strings.HasPrefix(location.Prefix, d.Receipt.Prefix)) {
			return receipt, domain.Problem("INVALID_INPUT", "connection_id", "结果目录不能与录制目录重叠")
		}
	}
	logger.InfoContext(ctx, "dataset.export_started", "episodes", len(snapshot.Samples), "sources", len(locations))
	directories := map[string]string{}
	for index, source := range slices.Sorted(maps.Keys(locations)) {
		if source != "" {
			d.Subdir = fmt.Sprintf("source-%03d/", index+1)
			directories[source] = d.Subdir
		}
		if err := s.exportRecording(ctx, &d, locations[source], snapshot.sourceSamples(source)); err != nil {
			return receipt, err
		}
	}
	d.Subdir = ""
	// 完成清单勾连输出序号和只读来源，禁止记录私有存储路径。
	var origins []Origin
	if len(directories) > 0 {
		for _, sample := range snapshot.Samples {
			if sample.Origin == nil {
				return receipt, previewRevisionChanged()
			}
			origins = append(origins, *sample.Origin)
		}
	}
	if err := s.VerifyWorkflowInput(ctx, bindings); err != nil {
		return receipt, err
	}
	manifest, err := json.Marshal(struct {
		Dataset     string            `json:"dataset_id"`
		Episodes    int               `json:"episodes"`
		Files       []delivery.File   `json:"files"`
		Directories map[string]string `json:"sources,omitempty"`
		Origins     []Origin          `json:"origins,omitempty"`
	}{item.ID, len(snapshot.Samples), d.Files, directories, origins})
	if err != nil {
		return receipt, err
	}
	if err := d.Put(ctx, "_SUCCESS.json", manifest); err != nil {
		return receipt, err
	}
	logger.InfoContext(ctx, "dataset.export_verified", "files", d.Receipt.Files, "reused", d.Receipt.Reused)
	return d.Receipt, nil
}

// exportRecording 在各自子目录还原一套完整的原始索引与媒体，同步写入帧语言与示范标注。
func (s *DatasetService) exportRecording(
	ctx context.Context,
	d *delivery.Transfer,
	location storage.Location,
	samples []PreviewSample,
) error {
	files, err := s.openRecording(ctx, d.Workspace, location, "")
	if err != nil {
		return err
	}
	records, err := files.scan(ctx)
	if err != nil {
		return err
	}
	if len(records) != len(samples) {
		return previewRevisionChanged()
	}
	allowed := make(map[string]bool)
	labels := make(map[int64]lerobot.Labels, len(records))
	var lines bytes.Buffer
	encoder := json.NewEncoder(&lines)
	for i, record := range records {
		sample := samples[i]
		current := sampleFor(location, record)
		if current.ID != sample.ID || current.Revision != sample.Revision {
			return previewRevisionChanged()
		}
		for _, object := range record.Objects {
			allowed[object.Key] = true
		}
		labels[record.Episode.Index] = lerobot.Labels{
			FPS:         record.Episode.FPS,
			Length:      record.Episode.Length,
			Actions:     sample.Episode.ActionSegments,
			Annotations: sample.Annotations,
		}
		if err := encoder.Encode(sample); err != nil {
			return err
		}
	}

	// 不拷贝同前缀下的其他资料，只复制索引实际引用的分片与标准统计文件。
	frames := lerobot.NewFrameIndex(records)
	var info []byte
	for _, object := range files.objects {
		key := strings.TrimPrefix(object.Key, location.Prefix)
		if !allowed[object.Key] {
			continue
		}
		body, err := files.ReadSmall(ctx, d.Workspace, location, object, maxVideoBytes)
		if err != nil {
			return err
		}
		if strings.HasPrefix(key, "scores/") {
			if err := lerobot.ValidateScores(ctx, records, body); err != nil {
				return err
			}
		}
		if strings.HasPrefix(key, "data/") {
			if err := frames.ValidateShard(ctx, object, body); err != nil {
				return err
			}
			body, err = lerobot.AnnotatedFrames(ctx, body, labels)
			if err != nil {
				return err
			}
		}
		if key == "meta/info.json" {
			info, err = lerobot.AnnotatedInfo(body, labels)
			if err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(key, "meta/episodes/") {
			body, err = lerobot.AnnotatedIndex(ctx, body, labels)
			if err != nil {
				return err
			}
		}
		if err := d.Put(ctx, key, body); err != nil {
			return err
		}
	}
	if err := d.Put(ctx, "meta/annotations.jsonl", lines.Bytes()); err != nil {
		return err
	}
	return d.Put(ctx, "meta/info.json", info)
}
