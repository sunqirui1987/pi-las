// 本文件解析 LeRobot v3 目录和 Episode 索引；不下载视频或改写源文件。
package dataset

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
)

const (
	// LeRobotV3 是唯一允许登记的数据集格式。
	LeRobotV3           Format = "LEROBOT_V3"
	dataTemplate               = "data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet"
	videoTemplate              = "videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4"
	maxInfoBytes               = 1 << 20
	maxIndexBytes              = 32 << 20
	maxFramesPerEpisode        = 100000
)

var episodeFile = regexp.MustCompile("^meta/episodes/chunk-[0-9]{3,9}/file-[0-9]{3,9}[.]parquet$")
var cameraKey = regexp.MustCompile("^[A-Za-z0-9_.-]{1,128}$")

// CameraSegment 描述共享 MP4 内的左闭右开区间，单位为秒。
type CameraSegment struct {
	Key  string  `json:"camera_key"`
	From float64 `json:"from_seconds"`
	To   float64 `json:"to_seconds"`
}

// cameraSource 固定相机对应的对象，不进入公开 Episode 摘要。
type cameraSource struct {
	Key    string      `json:"camera_key"`
	Object kodo.Object `json:"object"`
}

// Episode 是可公开的索引摘要，不含对象地址和轨迹正文。
type Episode struct {
	Index   int64           `json:"episode_index"`
	Length  int64           `json:"length"`
	FPS     float64         `json:"fps"`
	Cameras []CameraSegment `json:"cameras"`
	Tasks   []string        `json:"tasks,omitempty"`
}

// feature 只读取解析向量维度和视频键所需字段。
type feature struct {
	Type  string `json:"dtype"`
	Shape []int  `json:"shape"`
}

// datasetInfo 是本服务消费的 v3 元数据，未知字段不外发。
type datasetInfo struct {
	Version   string             `json:"codebase_version"`
	FPS       float64            `json:"fps"`
	Episodes  *int64             `json:"total_episodes"`
	Frames    *int64             `json:"total_frames"`
	Tasks     *int64             `json:"total_tasks"`
	DataPath  string             `json:"data_path"`
	VideoPath string             `json:"video_path"`
	Features  map[string]feature `json:"features"`
}

// episodeSource 保留提取录制证据所需的分片内偏移和索引范围。
type episodeSource struct {
	Cameras    []cameraSource `json:"cameras"`
	Data       kodo.Object    `json:"data"`
	Start      int64          `json:"global_start"`
	Offset     int64          `json:"file_offset"`
	StateSize  int            `json:"state_size"`
	ActionSize int            `json:"action_size"`
	Tasks      int64          `json:"total_tasks"`
}

// recordingObjectReader 从已获准的来源按固定修订读取有界正文；上限以字节计。
type recordingObjectReader interface {
	// ReadSmall 按固定对象修订读取完整正文，超过字节上限或修订不符时返回错误。
	ReadSmall(context.Context, string, kodo.Location, kodo.Object, int64) ([]byte, error)
}

// scanEpisodes 验证任务和完整 Episode 索引，并为共享轨迹分片推导精确行范围。
func scanEpisodes(ctx context.Context, reader recordingObjectReader, account string, location kodo.Location, objects []kodo.Object) ([]Sample, error) {
	byKey := make(map[string]kodo.Object, len(objects))
	var indexes []kodo.Object
	for _, object := range objects {
		relative, ok := strings.CutPrefix(object.Key, location.Prefix)
		if !ok {
			return nil, invalidDataset("目录列举包含越界对象")
		}
		byKey[object.Key] = object
		if episodeFile.MatchString(relative) {
			indexes = append(indexes, object)
		}
	}
	infoObject := byKey[location.Prefix+"meta/info.json"]
	taskObject := byKey[location.Prefix+"meta/tasks.parquet"]
	if infoObject.Size <= 0 || taskObject.Size <= 0 {
		return nil, invalidDataset("缺少 meta/info.json 或 meta/tasks.parquet")
	}
	body, err := reader.ReadSmall(ctx, account, location, infoObject, maxInfoBytes)
	if err != nil {
		return nil, err
	}
	info, cameras, err := parseInfo(body)
	if err != nil {
		return nil, err
	}
	if err := validateTasks(ctx, reader, account, location, taskObject, *info.Tasks); err != nil {
		return nil, err
	}
	members := make([]Sample, 0, *info.Episodes)
	for _, object := range indexes {
		body, err := reader.ReadSmall(ctx, account, location, object, maxIndexBytes)
		if err != nil {
			return nil, err
		}
		remaining := *info.Episodes - int64(len(members))
		err = visitParquet(ctx, body, 0, remaining, false, func(columns parquetColumns, row parquet.Row) error {
			member, err := episodeFromRow(columns, row, info, cameras, location, byKey, infoObject, taskObject, object)
			if err != nil {
				return err
			}
			members = append(members, member)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if int64(len(members)) != *info.Episodes {
		return nil, invalidDataset("Episode 元数据与 total_episodes 不一致")
	}
	slices.SortFunc(members, func(a, b Sample) int { return int(a.Episode.Index - b.Episode.Index) })
	return members, assignOffsets(members, *info.Frames)
}

// parseInfo 只允许 SDK 生成的相对路径模板，避免不可信模板参与路径拼接。
func parseInfo(body []byte) (datasetInfo, []string, error) {
	var info datasetInfo
	if err := json.Unmarshal(body, &info); err != nil || info.Version != "v3.0" {
		return info, nil, invalidDataset("meta/info.json 必须声明 LeRobot v3.0")
	}
	if info.FPS <= 0 || info.FPS > 1000 || info.DataPath != dataTemplate || info.VideoPath != videoTemplate {
		return info, nil, invalidDataset("FPS 或分片路径模板无效")
	}
	if info.Episodes == nil || *info.Episodes < 0 || *info.Episodes > maxSamples || info.Frames == nil || *info.Frames < 0 || info.Tasks == nil || *info.Tasks < 0 || *info.Tasks > maxSamples {
		return info, nil, invalidDataset("Episode、任务或帧总数缺失或超限")
	}
	var cameras []string
	for key, feature := range info.Features {
		if feature.Type != "video" {
			continue
		}
		if !cameraKey.MatchString(key) || key == "." || key == ".." {
			return info, nil, invalidDataset("相机键不是合法路径段")
		}
		cameras = append(cameras, key)
	}
	if len(cameras) == 0 || len(cameras) > 32 || vectorSize(info.Features["observation.state"]) == 0 || vectorSize(info.Features["action"]) == 0 {
		return info, nil, invalidDataset("需要视频相机和有效的一维状态、动作向量")
	}
	slices.Sort(cameras)
	return info, cameras, nil
}

// vectorSize 限制一维数值向量的长度，避免在执行时无界解码。
func vectorSize(feature feature) int {
	if len(feature.Shape) != 1 || feature.Shape[0] <= 0 || feature.Shape[0] > 4096 {
		return 0
	}
	return feature.Shape[0]
}

// validateTasks 检查 SDK 的 pandas 文本索引及连续的任务 ID，不保存任务正文。
func validateTasks(ctx context.Context, reader recordingObjectReader, account string, location kodo.Location, object kodo.Object, count int64) error {
	body, err := reader.ReadSmall(ctx, account, location, object, maxIndexBytes)
	if err != nil {
		return err
	}
	seen := make(map[int64]bool, count)
	err = visitParquet(ctx, body, 0, count, false, func(columns parquetColumns, row parquet.Row) error {
		index := columns.integer(row, "task_index")
		text := columns.values(row, "__index_level_0__")
		if index < 0 || index >= count || seen[index] || len(text) != 1 || text[0].Kind() != parquet.ByteArray || strings.TrimSpace(string(text[0].ByteArray())) == "" {
			return invalidDataset("任务索引或任务文本无效")
		}
		seen[index] = true
		return nil
	})
	if err != nil {
		return err
	}
	if int64(len(seen)) != count {
		return invalidDataset("任务数与 info.json 不一致")
	}
	return nil
}

// episodeFromRow 固定 Episode 关联的索引、轨迹和每个相机的对象修订。
func episodeFromRow(columns parquetColumns, row parquet.Row, info datasetInfo, cameras []string, location kodo.Location, byKey map[string]kodo.Object, infoObject, tasks, indexObject kodo.Object) (Sample, error) {
	index := columns.integer(row, "episode_index")
	length := columns.integer(row, "length")
	start := columns.integer(row, "dataset_from_index")
	end := columns.integer(row, "dataset_to_index")
	if index < 0 || index >= *info.Episodes || length <= 0 || length > maxFramesPerEpisode || start < 0 || end <= start || end > *info.Frames || end-start != length {
		return Sample{}, invalidDataset("Episode 编号、长度或全局帧范围无效")
	}
	data := byKey[location.Prefix+shardPath("data", ".parquet", columns, row, "data")]
	if data.Size <= 0 {
		return Sample{}, invalidDataset("Episode 引用的轨迹分片缺失")
	}
	parts := []kodo.Object{infoObject, tasks, data}
	sources := make([]cameraSource, 0, len(cameras))
	episode := Episode{
		Index: index, Length: length, FPS: info.FPS,
		Cameras: make([]CameraSegment, 0, len(cameras)),
		Tasks:   episodeTaskLabels(columns, row),
	}
	for _, key := range cameras {
		prefix := "videos/" + key
		video := byKey[location.Prefix+shardPath(prefix, ".mp4", columns, row, prefix)]
		from := columns.number(row, prefix+"/from_timestamp")
		to := columns.number(row, prefix+"/to_timestamp")
		if video.Size <= 0 || !finite(from) || !finite(to) || from < 0 || to <= from {
			return Sample{}, invalidDataset("Episode 引用的相机视频缺失或时间范围无效")
		}
		parts = append(parts, video)
		sources = append(sources, cameraSource{Key: key, Object: video})
		episode.Cameras = append(episode.Cameras, CameraSegment{Key: key, From: from, To: to})
	}
	sample := sampleFor(location, index, indexObject, parts)
	sample.Episode = episode
	sample.Source = episodeSource{Cameras: sources, Data: data, Start: start, StateSize: vectorSize(info.Features["observation.state"]), ActionSize: vectorSize(info.Features["action"]), Tasks: *info.Tasks}
	return sample, nil
}

// episodeTaskLabels 从 SDK 的 Episode 索引读取可选任务文本，仅显示有界摘要。
func episodeTaskLabels(columns parquetColumns, row parquet.Row) []string {
	const maxLabels = 16
	const maxLabelBytes = 1024
	var labels []string
	for _, value := range columns.values(row, "tasks") {
		if len(labels) == maxLabels {
			break
		}
		if value.Kind() != parquet.ByteArray || len(value.ByteArray()) > maxLabelBytes {
			continue
		}
		label := strings.TrimSpace(string(value.ByteArray()))
		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	return labels
}

// shardPath 只使用合法整数索引，拒绝缺列而非默认为第零分片。
func shardPath(directory, extension string, columns parquetColumns, row parquet.Row, prefix string) string {
	chunk := columns.integer(row, prefix+"/chunk_index")
	file := columns.integer(row, prefix+"/file_index")
	if chunk < 0 || file < 0 || chunk > 999999999 || file > 999999999 {
		return ""
	}
	return fmt.Sprintf("%s/chunk-%03d/file-%03d%s", directory, chunk, file, extension)
}

// assignOffsets 按全局顺序验证无间隙且无重叠，并为共享 Parquet 分片定位起始行。
func assignOffsets(members []Sample, total int64) error {
	var next int64
	offsets := make(map[string]int64)
	for i := range members {
		member := &members[i]
		if member.Episode.Index != int64(i) || member.Source.Start != next {
			return invalidDataset("Episode 索引重复或全局帧范围不连续")
		}
		member.Source.Offset = offsets[member.Source.Data.Key]
		offsets[member.Source.Data.Key] += member.Episode.Length
		next += member.Episode.Length
	}
	if next != total {
		return invalidDataset("Episode 帧数与 total_frames 不一致")
	}
	return nil
}

// invalidDataset 提供不含客户原始数据和存储地址的格式错误。
func invalidDataset(reason string) error {
	return domain.Problem("INVALID_INPUT", "location", reason)
}
