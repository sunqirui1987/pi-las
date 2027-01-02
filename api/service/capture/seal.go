// 本文件在事务外按不可变分片生成数据集，行锁内复核清单并提交文件与封存回执。
package capture

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/service/internal/lerobot"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// seal 为服务端结束清单附上实际生成的格式与文件数。
type seal struct {
	// Finish 固定已校验的通道清单。
	Finish
	Format string `json:"format"`
	Files  int    `json:"files"`
}

// outputFormat 只根据已提交的封存清单判定输出，历史录制不推断成新格式。
func outputFormat(row entity.Capture) string {
	var manifest seal
	if json.Unmarshal(row.Manifest, &manifest) != nil {
		return ""
	}
	return manifest.Format
}

// PrepareFinish 在幂等重放检查后生成文件，不占用数据库事务或录制行锁。
func (s *Service) PrepareFinish(ctx context.Context, finish Finish) (Prepared, error) {
	row, err := s.load(ctx, finish.Header)
	if err != nil {
		return Prepared{}, err
	}
	if !receiving(row.State) {
		return Prepared{}, conflict()
	}
	parts, err := s.repo.Parts(ctx, row)
	if err != nil {
		return Prepared{}, err
	}
	if err := verifyTotals(row, parts, finish); err != nil {
		return Prepared{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	select {
	case s.builders <- struct{}{}:
		defer func() {
			<-s.builders
		}()
	case <-ctx.Done():
		return Prepared{}, ctx.Err()
	}
	logger := logging.FromContext(ctx).With("recording_id", row.ID)
	revision := sealRevision(parts)
	files, err := s.buildFiles(ctx, row, parts, revision)
	if err != nil {
		logger.LogAttrs(ctx, slog.LevelWarn, "capture.generation_failed", logging.ErrorAttrs(err)...)
		return Prepared{}, err
	}
	logger.InfoContext(ctx, "capture.files_prepared", "files", len(files))
	return Prepared{files: files, revision: revision}, nil
}

// sealRevision 对按通道和序号排列的定长分片摘要取摘要。每片已包含通道和序号，声明在录制期间不可变。
func sealRevision(parts []entity.CapturePart) string {
	var digests strings.Builder
	for _, part := range parts {
		digests.WriteString(part.Digest)
	}
	return cloudfile.Digest([]byte(digests.String()))
}

// buildFiles 逐片校验摘要，按声明顺序拼接特征，避免通道名排序改变状态列含义。
func (s *Service) buildFiles(ctx context.Context, row entity.Capture, parts []entity.CapturePart, revision string) ([]entity.CaptureFile, error) {
	var begin Begin
	if err := json.Unmarshal(row.Declaration, &begin); err != nil {
		return nil, err
	}
	var channels []*lerobot.Channel
	var count int
	for _, stream := range begin.Streams {
		channel := &lerobot.Channel{Key: stream.Key, Hz: stream.Hz, Action: stream.Kind == "action"}
		for _, field := range stream.Fields {
			channel.Units = append(channel.Units, field.Unit)
		}
		for _, part := range parts {
			if part.Channel != stream.Key {
				continue
			}
			count += part.Samples
			if count > 1000000 {
				return nil, domain.Problem("DATASET_LIMIT", "streams", "单次采集最多处理一百万条消息")
			}
			body, err := cloudfile.Read(ctx, s.cloud, row.WorkspaceID, part.CloudFile)
			if err != nil {
				return nil, err
			}
			if err := appendPart(ctx, channel, stream, body); err != nil {
				return nil, err
			}
		}
		channels = append(channels, channel)
	}
	robot := begin.RobotType
	// 单独声明型号时按型号分组，未单独声明的设备以现场提供的设备标识隔离。
	if robot == "" {
		robot = begin.Device
	}
	bodies, err := lerobot.Build(ctx, robot, begin.Task, channels)
	if err != nil {
		return nil, err
	}
	bodies["meta/streams.json"], err = json.Marshal(begin.Streams)
	if err != nil {
		return nil, err
	}
	root, err := cloudfile.Target(ctx, s.cloud, row.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 || parts[0].ConnectionID != root.ConnectionID || parts[0].Bucket != root.Bucket || parts[0].Prefix != root.Prefix {
		return nil, conflict()
	}
	// 补传改变清单时不得覆盖先前已写的部分文件，同一清单仍复用已核验的对象。
	prefix := storage.CapturePrefix(row.ID) + revision + "/lerobot/"
	total := 0
	for _, body := range bodies {
		total += len(body)
		if total > 256<<20 {
			return nil, domain.Problem("DATASET_LIMIT", "streams", "生成的数据集超过 256 MiB")
		}
	}
	refs, err := cloudfile.WriteRecording(ctx, s.cloud, row.WorkspaceID, root, storage.Location{}, prefix, bodies)
	if err != nil {
		return nil, err
	}
	var files []entity.CaptureFile
	for _, path := range slices.Sorted(maps.Keys(refs)) {
		files = append(files, entity.CaptureFile{
			WorkspaceID: row.WorkspaceID,
			RecordingID: row.ID,
			Path:        path,
			CloudFile:   refs[path],
		})
	}
	return files, nil
}

// appendPart 将已验证的数值和 CDR 解成观测，任何不一致都拒绝整份数据集。
func appendPart(ctx context.Context, c *lerobot.Channel, stream Stream, body []byte) error {
	var part Part
	if err := json.Unmarshal(body, &part); err != nil {
		return err
	}
	names := make([]string, len(stream.Fields))
	for i, f := range stream.Fields {
		names[i] = f.Name
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(part.JSONL, "\n"), "\n") {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row struct {
			Time   string    `json:"t_ns"`
			Values []float64 `json:"values"`
			CDR    string    `json:"cdr_base64"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return err
		}
		sample := lerobot.Sample{Values: row.Values, Names: names}
		if stream.Encoding == "cdr" {
			var err error
			sample, err = lerobot.Decode(stream.MessageType, row.CDR)
			if err != nil {
				return err
			}
		}
		if err := c.Add(nanoseconds(row.Time), sample); err != nil {
			return err
		}
	}
	return nil
}
