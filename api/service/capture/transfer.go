// 本文件处理原始录制状态转换，写入由回执事务串行化，状态查询不创建检查点。
package capture

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/internal/cloudfile"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Progress 返回已确认片号的半开区间。
type Progress struct {
	Key     string   `json:"key"`
	Ranges  [][2]int `json:"confirmed_ranges"`
	Samples int      `json:"samples"`
}

// Reply 仅包含确认信息，不回显原文。
type Reply struct {
	Format    string     `json:"format,omitempty"`
	CaptureID string     `json:"capture_id"`
	State     string     `json:"state"`
	Key       string     `json:"key,omitempty"`
	Seq       *int       `json:"seq,omitempty"`
	SHA256    string     `json:"sha256,omitempty"`
	Bytes     int        `json:"bytes,omitempty"`
	Streams   []Progress `json:"streams,omitempty"`
}

// Prepared 携带已校验的分片或待提交的 LeRobot 文件，事务内不执行编码。
type Prepared struct {
	revision string
	files    []entity.CaptureFile
	part     entity.CapturePart
}

// conflict 区分不可重试的操作冲突和可补传的缺片。
func conflict() error {
	return domain.Problem("CONFLICT", "capture_id", "操作编号、录制状态或已确认内容不允许本次写入")
}

// load 核对本次调用凭证、录制窗口和现场操作编号。
func (s *Service) load(ctx context.Context, h Header) (entity.Capture, error) {
	actor, err := auth.RequireDevice(ctx)
	if err != nil {
		return entity.Capture{}, err
	}
	if !identifier.MatchString(h.CaptureID) {
		return entity.Capture{}, invalid("capture_id", "操作编号仅允许 1 至 80 个字母、数字、下划线和短横线")
	}
	// 分片校验和外部上传期间可能被撤销。提交时共享锁与管理员撤销按提交顺序生效。
	if actor.DeviceKeyID != "" {
		if _, err := s.keys.ResolveToken(ctx, actor.DeviceKeyID, actor.WorkspaceID); err != nil {
			return entity.Capture{}, err
		}
	}
	row, err := s.repo.Recording(ctx, actor, actor.Subject)
	if err != nil {
		return row, err
	}
	if row.CaptureID != "" && row.CaptureID != h.CaptureID {
		return row, conflict()
	}
	return row, nil
}

// PreparePart 在回执事务外按不可变声明校验大报文。
func (s *Service) PreparePart(ctx context.Context, p Part) (Prepared, error) {
	row, err := s.load(ctx, p.Header)
	if err != nil {
		return Prepared{}, err
	}
	if !receiving(row.State) {
		return Prepared{}, conflict()
	}
	var begin Begin
	if err := json.Unmarshal(row.Declaration, &begin); err != nil {
		return Prepared{}, err
	}
	for _, stream := range begin.Streams {
		if stream.Key != p.Key {
			continue
		}
		part, err := p.validateSamples(stream)
		if err != nil {
			return Prepared{}, err
		}
		return s.uploadPart(ctx, row, p, part)
	}
	return Prepared{}, invalid("key", "请使用已声明的通道")
}

// uploadPart 在外发前排除已知冲突和超限分片。并发写入在回执事务内再次裁决。
func (s *Service) uploadPart(ctx context.Context, row entity.Capture, p Part, part entity.CapturePart) (Prepared, error) {
	body, err := json.Marshal(p)
	if err != nil {
		return Prepared{}, err
	}
	existing, err := s.repo.Parts(ctx, row)
	if err != nil {
		return Prepared{}, err
	}
	root, err := cloudfile.Target(ctx, s.cloud, row.WorkspaceID)
	if err != nil {
		return Prepared{}, err
	}
	part.RecordingID = row.ID
	part.WorkspaceID = row.WorkspaceID
	part.Size = int64(len(body))
	part.Digest = cloudfile.Digest(body)
	part.ConnectionID = root.ConnectionID
	part.Prefix = root.Prefix
	part.Bucket = root.Bucket
	if _, err := checkPart(row, existing, part); err != nil {
		return Prepared{}, err
	}
	// 相同内容重传只会触发回读核验，冲突片不能覆盖已有对象。
	key := storage.CapturePrefix(row.ID) + "parts/" + part.Digest + ".json"
	ref, err := cloudfile.Write(ctx, s.cloud, row.WorkspaceID, root, key, body)
	if err != nil {
		return Prepared{}, err
	}
	part.CloudFile = ref
	return Prepared{part: part}, nil
}

// Apply 持有行锁后重新校验状态，再与幂等回执一起提交。
func (s *Service) Apply(ctx context.Context, h Header, event any, prepared Prepared) (Reply, error) {
	row, err := s.load(ctx, h)
	if err != nil {
		return Reply{}, err
	}
	previous := row.State
	reply := Reply{CaptureID: h.CaptureID}
	switch e := event.(type) {
	case *Begin:
		if err := e.validate(); err != nil {
			return Reply{}, err
		}
		body, err := json.Marshal(e)
		if err != nil {
			return Reply{}, err
		}
		if len(row.Plan) > 0 && row.Device != e.Device {
			return Reply{}, conflict()
		}
		if previous != "WAITING" && previous != "LAUNCHING" && (previous != "RECEIVING" || !bytes.Equal(body, row.Declaration)) {
			return Reply{}, conflict()
		}
		row.CaptureID = h.CaptureID
		row.Declaration = body
		row.Device = e.Device
		row.StartedAt = e.RecordedAt
		row.State = "RECEIVING"
	case *Part:
		if !receiving(previous) || prepared.part.Size <= 0 || prepared.part.RecordingID != row.ID || prepared.part.WorkspaceID != row.WorkspaceID {
			return Reply{}, conflict()
		}
		if err := s.accept(ctx, &row, prepared.part); err != nil {
			return Reply{}, err
		}
		reply.Key = e.Key
		reply.Seq = e.Seq
		reply.Bytes = len(e.JSONL)
		reply.SHA256 = e.SHA256
	case *Finish:
		if !receiving(previous) {
			return Reply{}, conflict()
		}
		parts, err := s.repo.Parts(ctx, row)
		if err != nil {
			return Reply{}, err
		}
		if err := verifyTotals(row, parts, *e); err != nil {
			return Reply{}, err
		}
		// 云端写入期间允许补传，锁内只能发布与所读分片完全相同的清单。
		if sealRevision(parts) != prepared.revision {
			return Reply{}, conflict()
		}
		if len(prepared.files) == 0 || prepared.files[0].RecordingID != row.ID || prepared.files[0].WorkspaceID != row.WorkspaceID {
			return Reply{}, conflict()
		}
		if err := s.repo.SaveFiles(ctx, prepared.files); err != nil {
			return Reply{}, err
		}
		row.Manifest, err = json.Marshal(seal{Finish: *e, Format: entity.DatasetFormat, Files: len(prepared.files)})
		if err != nil {
			return Reply{}, err
		}
		duration := nanoseconds(e.Duration)
		row.DurationNS = &duration
		row.State = "SEALED"
		reply.Format = entity.DatasetFormat
	case *Abort:
		if !receiving(previous) || e.Reason != "OPERATOR_CANCELLED" {
			return Reply{}, conflict()
		}
		row.State = "ABORTED"
	default:
		return Reply{}, invalid("op", "未知采集操作")
	}
	reply.State = row.State
	return reply, s.repo.SaveCapture(ctx, row, previous)
}

// accept 允许乱序，不允许片号复用、时间重叠或跨越相邻片的时序。
func (s *Service) accept(ctx context.Context, row *entity.Capture, part entity.CapturePart) error {
	existing, err := s.repo.Parts(ctx, *row)
	if err != nil {
		return err
	}
	duplicate, err := checkPart(*row, existing, part)
	if err != nil || duplicate {
		return err
	}
	row.Parts++
	row.Bytes += part.Size
	return s.repo.AddPart(ctx, &part)
}

// checkPart 保证同一采集不会跨结果目录，返回是否为可以复用的重复报文。
func checkPart(row entity.Capture, existing []entity.CapturePart, part entity.CapturePart) (bool, error) {
	for _, other := range existing {
		if other.ConnectionID != part.ConnectionID || other.Prefix != part.Prefix || other.Bucket != part.Bucket {
			return false, conflict()
		}
		if other.Channel != part.Channel {
			continue
		}
		if other.Seq == part.Seq {
			if other.Digest != part.Digest {
				return false, conflict()
			}
			return true, nil
		}
		if other.Seq < part.Seq && other.EndNS > part.StartNS || other.Seq > part.Seq && other.StartNS < part.EndNS {
			return false, conflict()
		}
	}
	if row.Parts >= maxParts || row.Bytes+part.Size > 256<<20 {
		return false, domain.Problem("DATASET_LIMIT", "", "单条录制最多 4096 片、256 MiB")
	}
	return false, nil
}

// verifyTotals 逐路核对尾片和总量，客户端不能缩小清单掩盖坏片。
func verifyTotals(row entity.Capture, parts []entity.CapturePart, finish Finish) error {
	var begin Begin
	if err := json.Unmarshal(row.Declaration, &begin); err != nil {
		return err
	}
	duration := nanoseconds(finish.Duration)
	if duration <= 0 || finish.Gaps == nil || len(finish.Gaps) > 0 || len(finish.Streams) != len(begin.Streams) {
		return invalid("streams", "结束清单须覆盖全部通道，存在现场漏采时请重新录制")
	}
	totals := make(map[string]Total)
	for _, total := range finish.Streams {
		if total.Parts < 1 || total.Parts > maxParts || total.Samples < 1 {
			return invalid("streams", "通道总量无效")
		}
		totals[total.Key] = total
	}
	for _, stream := range begin.Streams {
		total, ok := totals[stream.Key]
		if !ok {
			return invalid("streams", "缺少已声明的通道")
		}
		count, samples := 0, 0
		for _, part := range parts {
			if part.Channel != stream.Key {
				continue
			}
			if part.EndNS > duration || part.Seq >= total.Parts {
				return conflict()
			}
			count++
			samples += part.Samples
		}
		if count != total.Parts {
			return domain.Problem("PARTS_MISSING", "streams", "请查询 status，按 confirmed_ranges 对照本地清单补齐分片")
		}
		if samples != total.Samples {
			return conflict()
		}
	}
	return nil
}

// Status 从已提交的片号重建区间，网关重启后无需依赖进程缓存。
func (s *Service) Status(ctx context.Context, h Header) (Reply, error) {
	row, err := s.load(ctx, h)
	if err != nil {
		return Reply{}, err
	}
	reply := Reply{CaptureID: h.CaptureID, State: row.State, Format: outputFormat(row)}
	if len(row.Declaration) == 0 {
		return reply, nil
	}
	var begin Begin
	if err := json.Unmarshal(row.Declaration, &begin); err != nil {
		return Reply{}, err
	}
	parts, err := s.repo.Parts(ctx, row)
	if err != nil {
		return Reply{}, err
	}
	for _, stream := range begin.Streams {
		progress := Progress{Key: stream.Key, Ranges: [][2]int{}}
		for _, part := range parts {
			if part.Channel != stream.Key {
				continue
			}
			progress.Samples += part.Samples
			last := len(progress.Ranges) - 1
			if last < 0 || progress.Ranges[last][1] != part.Seq {
				progress.Ranges = append(progress.Ranges, [2]int{part.Seq, part.Seq + 1})
			} else {
				progress.Ranges[last][1]++
			}
		}
		reply.Streams = append(reply.Streams, progress)
	}
	return reply, nil
}
