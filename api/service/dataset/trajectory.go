// 本文件读取固定 Episode 的轨迹范围，并输出不含原始向量的检查数据。
package dataset

import (
	"context"
	"slices"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

// maxTrajectoryBytes 是读取一个共享轨迹分片的字节上限。
const maxTrajectoryBytes = 128 << 20

// recordingEvidenceReader 能读取证据正文，并在派生结束后复核引用对象。
type recordingEvidenceReader interface {
	// recordingObjectReader 支持按固定修订和字节上限读取录制对象。
	recordingObjectReader
	// Verify 检查对象修订仍与固定引用一致，删除或同键替换均返回错误。
	Verify(context.Context, string, kodo.Location, kodo.Object) error
}

// Trajectory 表示一个 Episode 的轨迹检查输入，时间戳以秒计。
type Trajectory struct {
	Sample         Sample
	Timestamps     []float64
	TaskIndices    []int64
	InvalidVectors int
}

// ReadTrajectory 按快照和选定范围读取，不重新列举目录或外发数据。
func (s *DatasetService) ReadTrajectory(ctx context.Context, snapshotID, sampleID string) (Trajectory, error) {
	input, err := s.episodeInput(ctx, snapshotID, sampleID)
	if err != nil {
		return Trajectory{}, err
	}
	return readTrajectory(ctx, s.storage, input)
}

// readTrajectory 校验已授权的 Episode 轨迹和对应的对象修订。
func readTrajectory(ctx context.Context, reader recordingEvidenceReader, input episodeInput) (Trajectory, error) {
	read, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	body, err := reader.ReadSmall(read, input.account, input.location, input.sample.Source.Data, maxTrajectoryBytes)
	if err != nil {
		return Trajectory{}, err
	}
	trajectory, err := parseTrajectory(read, input.sample, body)
	if err != nil {
		return Trajectory{}, err
	}
	// 读取后重新核对相机和元数据，避免返回混合修订。
	if err := verifySample(read, reader, input.account, input.location, input.sample); err != nil {
		return Trajectory{}, err
	}
	return trajectory, nil
}

// episodeInput 是一次读取需要的授权边界及固定对象引用。
type episodeInput struct {
	account  string
	location kodo.Location
	sample   Sample
}

// episodeInput 通过本人快照定位样本，禁止调用者自行提供对象引用。
func (s *DatasetService) episodeInput(ctx context.Context, snapshotID, sampleID string) (episodeInput, error) {
	identity, err := authz.Require(ctx, authz.ReadDataset)
	if err != nil {
		return episodeInput{}, err
	}
	snapshot, err := s.repository.Snapshot(ctx, identity.WorkspaceID, snapshotID)
	if err != nil {
		return episodeInput{}, err
	}
	if !snapshot.Location.Valid() {
		return episodeInput{}, revisionConflict()
	}
	index := slices.IndexFunc(snapshot.Members, func(sample Sample) bool { return sample.ID == sampleID })
	if index < 0 {
		return episodeInput{}, domain.Problem("NO_READABLE_SAMPLE", "sample_id", "快照中没有指定的 Episode")
	}
	return episodeInput{account: identity.WorkspaceID, location: snapshot.Location, sample: snapshot.Members[index]}, nil
}

// parseTrajectory 验证行归属及索引，保留时序和任务检查所需的最小信息。
func parseTrajectory(ctx context.Context, sample Sample, body []byte) (Trajectory, error) {
	result := Trajectory{Sample: sample, Timestamps: make([]float64, 0, sample.Episode.Length)}
	seen := make(map[int64]bool)
	err := visitParquet(ctx, body, sample.Source.Offset, sample.Episode.Length, true, func(columns parquetColumns, row parquet.Row) error {
		frame := int64(len(result.Timestamps))
		task := columns.integer(row, "task_index")
		timestamp := columns.number(row, "timestamp")
		if columns.integer(row, "episode_index") != sample.Episode.Index || columns.integer(row, "frame_index") != frame || task < 0 || task >= sample.Source.Tasks || !finite(timestamp) || timestamp < 0 {
			return invalidDataset("Episode 轨迹行的归属、帧索引、任务或时间戳无效")
		}
		if _, present := columns["index"]; present && columns.integer(row, "index") != sample.Source.Start+frame {
			return invalidDataset("轨迹全局帧索引与 Episode 范围不一致")
		}
		if !validVector(columns.values(row, "observation.state"), sample.Source.StateSize) || !validVector(columns.values(row, "action"), sample.Source.ActionSize) {
			result.InvalidVectors++
		}
		if !seen[task] {
			seen[task] = true
			result.TaskIndices = append(result.TaskIndices, task)
		}
		result.Timestamps = append(result.Timestamps, timestamp)
		return nil
	})
	if err != nil {
		return Trajectory{}, err
	}
	slices.Sort(result.TaskIndices)
	return result, nil
}

// validVector 核对向量维度和可用值，不返回客户原始输入。
func validVector(values []parquet.Value, size int) bool {
	if len(values) != size {
		return false
	}
	for _, value := range values {
		if !finite(asNumber(value)) {
			return false
		}
	}
	return true
}
