// 本文件将固定结果物化为独立 LeRobot 目录。逐对象校验，最后写清单，不在事务内访问云端。
package dataset

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// ResultWriter 只能向授权的独立目录写入结果，不能修改读取授权。
type ResultWriter interface {
	// Targets 列出结果根。
	Targets(context.Context, string) ([]storage.Location, error)
	// WriteResult 写入并核验单个文件，已存在且一致时返回 true。
	WriteResult(context.Context, string, storage.Location, string, []byte) (bool, error)
}

// ExportReceipt 是无凭证的完整交付记录。
type ExportReceipt struct {
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix"`
	Files  int    `json:"files"`
	Reused int    `json:"reused"`
	Bytes  int64  `json:"bytes"`
}

// exportFile 标记完整数据集所需的相对路径和内容摘要。
type exportFile struct {
	Path   string `json:"path"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}

// Targets 按控制台成员身份列出独立的结果根。
func (s *DatasetService) Targets(ctx context.Context) ([]storage.Location, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return nil, err
	}
	return s.writer.Targets(ctx, actor.WorkspaceID)
}

// delivery 只存在于本次请求，重入时由云端内容确认已完成的对象。
type delivery struct {
	root      storage.Location
	workspace string
	relative  string
	subdir    string
	files     []exportFile
	receipt   ExportReceipt
	writer    ResultWriter
}

// put 逐文件写入并记录已确认内容。
func (d *delivery) put(ctx context.Context, key string, data []byte) error {
	key = d.subdir + key
	reused, err := d.writer.WriteResult(ctx, d.workspace, d.root, d.relative+key, data)
	if err != nil {
		return err
	}
	if reused {
		d.receipt.Reused++
	}
	d.receipt.Files++
	d.receipt.Bytes += int64(len(data))
	d.files = append(d.files, exportFile{
		Path:   key,
		Size:   len(data),
		SHA256: fmt.Sprintf("%x", sha256.Sum256(data)),
	})
	return nil
}

// Export 只允许从不可变结果导出。目录由数据集 ID 与实际输入修订决定，不接受任意对象路径。
func (s *DatasetService) Export(ctx context.Context, id, connection string) (receipt ExportReceipt, err error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return receipt, err
	}
	targets, err := s.Targets(ctx)
	if err != nil {
		return receipt, err
	}
	idx := slices.IndexFunc(targets, func(item storage.Location) bool { return item.ConnectionID == connection })
	if idx < 0 {
		return receipt, domain.Problem("NO_ALLOWED_ROUTE", "connection_id", "请选择已启用的结果存储")
	}
	item, err := s.Detail(ctx, id)
	if err != nil {
		return receipt, err
	}
	if item.Result == nil || !storage.ValidKey(item.ID) || strings.Contains(item.ID, "/") {
		return receipt, domain.Problem("INVALID_INPUT", "dataset_id", "请先生成结果数据集")
	}
	root := targets[idx]
	prefix := item.ID + "/"
	d := delivery{
		root:      root,
		workspace: actor.WorkspaceID,
		relative:  prefix,
		writer:    s.writer,
		receipt:   ExportReceipt{Bucket: root.Bucket, Prefix: root.Prefix + prefix},
	}
	logger := logging.FromContext(ctx).With("dataset_id", item.ID, "connection_id", root.ConnectionID)
	defer func() {
		if err != nil {
			logger.With("verified_files", d.receipt.Files).LogAttrs(ctx, slog.LevelWarn, "dataset.export_failed", logging.ErrorAttrs(err)...)
		}
	}()
	locations := item.Result.Sources
	if len(locations) == 0 {
		locations = map[string]storage.Location{"": item.Location}
	}
	for _, location := range locations {
		if root.Bucket == location.Bucket && (strings.HasPrefix(d.receipt.Prefix, location.Prefix) || strings.HasPrefix(location.Prefix, d.receipt.Prefix)) {
			return receipt, domain.Problem("INVALID_INPUT", "connection_id", "结果目录不能与录制目录重叠")
		}
	}
	if err := s.VerifyWorkflowInput(ctx, item.ID, *item.Result); err != nil {
		return receipt, err
	}
	logger.InfoContext(ctx, "dataset.export_started", "episodes", len(item.Result.Samples), "sources", len(locations))
	directories := map[string]string{}
	for index, id := range slices.Sorted(maps.Keys(locations)) {
		if id != "" {
			d.subdir = fmt.Sprintf("source-%03d/", index+1)
			directories[id] = d.subdir
		}
		if err := s.exportRecording(ctx, &d, locations[id], item.Result.sourceSamples(id)); err != nil {
			return receipt, err
		}
	}
	d.subdir = ""
	// 完成清单勾连输出序号和只读来源，禁止记录私有存储路径。
	var origins []Origin
	if len(directories) > 0 {
		for _, sample := range item.Result.Samples {
			if sample.Origin == nil {
				return receipt, previewRevisionChanged()
			}
			origins = append(origins, *sample.Origin)
		}
	}
	if err := s.VerifyWorkflowInput(ctx, item.ID, *item.Result); err != nil {
		return receipt, err
	}
	manifest, err := json.Marshal(struct {
		Dataset     string            `json:"dataset_id"`
		Episodes    int               `json:"episodes"`
		Files       []exportFile      `json:"files"`
		Directories map[string]string `json:"sources,omitempty"`
		Origins     []Origin          `json:"origins,omitempty"`
	}{item.ID, len(item.Result.Samples), d.files, directories, origins})
	if err != nil {
		return receipt, err
	}
	if err := d.put(ctx, "_SUCCESS.json", manifest); err != nil {
		return receipt, err
	}
	logger.InfoContext(ctx, "dataset.export_verified", "files", d.receipt.Files, "reused", d.receipt.Reused)
	return d.receipt, nil
}

// exportRecording 在各自子目录还原一套完整的原始索引与媒体，仅重写标注列。
func (s *DatasetService) exportRecording(
	ctx context.Context,
	d *delivery,
	location storage.Location,
	samples []PreviewSample,
) error {
	objects, err := s.listObjects(ctx, d.workspace, location)
	if err != nil {
		return err
	}
	records, err := lerobot.Scan(ctx, s.storage, d.workspace, location, objects)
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
		labels[record.Episode.Index] = lerobot.Labels{Actions: sample.Episode.ActionSegments, Annotations: sample.Annotations}
		if err := encoder.Encode(sample); err != nil {
			return err
		}
	}

	// 不拷贝同前缀下的其他资料，只复制索引实际引用的分片与标准统计文件。
	var info []byte
	for _, object := range objects {
		key := strings.TrimPrefix(object.Key, location.Prefix)
		if !allowed[object.Key] && key != "meta/stats.json" {
			continue
		}
		body, err := s.storage.ReadSmall(ctx, d.workspace, location, object, maxVideoBytes)
		if err != nil {
			return err
		}
		if key == "meta/info.json" {
			info = body
			continue
		}
		if strings.HasPrefix(key, "meta/episodes/") {
			body, err = lerobot.AnnotatedIndex(ctx, body, labels)
			if err != nil {
				return err
			}
		}
		if err := d.put(ctx, key, body); err != nil {
			return err
		}
	}
	if err := d.put(ctx, "meta/annotations.jsonl", lines.Bytes()); err != nil {
		return err
	}
	return d.put(ctx, "meta/info.json", info)
}
