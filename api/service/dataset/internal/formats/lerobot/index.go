// Package lerobot 解析 LeRobot V3 的目录与 Episode 索引，不管理登记或下载视频。
package lerobot

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const (
	dataTemplate        = "data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet"
	videoTemplate       = "videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4"
	maxInfoBytes        = 1 << 20
	maxIndexBytes       = 32 << 20
	maxFramesPerEpisode = 100000
	// MaxVideoBytes 是登记、预览与交付共用的视频分片字节限制。
	MaxVideoBytes = 128 << 20
	// MaxEpisodes 限制一次读取的索引规模，也限定合法的 Episode 编号。
	MaxEpisodes = 20000
)

var episodeFile = regexp.MustCompile("^meta/episodes/chunk-[0-9]{3,9}/file-[0-9]{3,9}[.]parquet$")
var scoreFile = regexp.MustCompile("^scores/([A-Za-z0-9_.-]+)[.]parquet$")
var cameraKey = regexp.MustCompile("^[A-Za-z0-9_.-]{1,128}$")

// CameraSegment 描述共享 MP4 内的左闭右开区间，单位为秒；对象引用不对外序列化。
type CameraSegment struct {
	DepthUnit string         `json:"depth_unit,omitempty"`
	Key       string         `json:"camera_key"`
	From      float64        `json:"from_seconds"`
	To        float64        `json:"to_seconds"`
	Object    storage.Object `json:"-"`
}

// Episode 是可公开的索引摘要，不含对象地址和轨迹正文。
type Episode struct {
	TrajectoryWindow int             `json:"trajectory_window,omitempty"`
	Index            int64           `json:"episode_index"`
	Length           int64           `json:"length"`
	FPS              float64         `json:"fps"`
	Cameras          []CameraSegment `json:"cameras"`
	Tasks            []string        `json:"tasks,omitempty"`
	ActionSegments   []ActionSegment `json:"action_segments,omitempty"`
}

// feature 只读取解析向量维度和视频键所需字段。
type feature struct {
	Info struct {
		Depth  bool   `json:"is_depth_map"`
		Unit   string `json:"depth_unit"`
		Format string `json:"video.pix_fmt"`
	} `json:"info"`
	Units []string        `json:"pi_las_units"`
	Names json.RawMessage `json:"names"`
	Type  string          `json:"dtype"`
	Shape []int           `json:"shape"`
}

// datasetInfo 是本服务消费的 v3 元数据，未知字段不外发。
type datasetInfo struct {
	Robot     string             `json:"robot_type"`
	Version   string             `json:"codebase_version"`
	FPS       float64            `json:"fps"`
	Episodes  *int64             `json:"total_episodes"`
	Frames    *int64             `json:"total_frames"`
	Tasks     *int64             `json:"total_tasks"`
	DataPath  string             `json:"data_path"`
	VideoPath string             `json:"video_path"`
	Features  map[string]feature `json:"features"`
}

// Record 将 Episode 摘要和组成它的对象关联，首个对象是 Episode 索引分片。
type Record struct {
	trajectory  storage.Object
	shardStart  int64
	shardLength int64
	taskCount   int64
	taskNames   []string
	features    map[string]feature
	Robot       string
	Annotations []Annotation
	Episode     Episode
	Objects     []storage.Object
	Scores      []storage.Object
	frameStart  int64
}

// ValidCameraKey 判定机位键是否能安全用作 LeRobot 对象路径的一段。
func ValidCameraKey(key string) bool {
	return cameraKey.MatchString(key) && key != "." && key != ".."
}

// ObjectReader 从已获准的来源按固定修订读取有界正文；上限以字节计。
type ObjectReader interface {
	// ReadSmall 按固定对象修订读取完整正文，超过字节上限或修订不符时返回错误。
	ReadSmall(context.Context, string, storage.Location, storage.Object, int64) ([]byte, error)
}

// Scan 验证完整 Episode 索引及其对象引用，按 Episode 编号返回。
func Scan(ctx context.Context, reader ObjectReader, workspaceID string, location storage.Location, objects []storage.Object) ([]Record, error) {
	byKey := make(map[string]storage.Object, len(objects))
	var indexes []storage.Object
	var scores []storage.Object
	for _, object := range objects {
		relative, ok := strings.CutPrefix(object.Key, location.Prefix)
		if !ok {
			return nil, invalidDataset("目录列举包含越界对象")
		}
		if _, duplicate := byKey[object.Key]; duplicate {
			return nil, invalidDataset("录制包含重复文件")
		}
		if strings.HasPrefix(relative, "scores/") && !strings.HasSuffix(relative, "/") {
			if !scoreFile.MatchString(relative) || object.Size <= 0 || object.Size > MaxVideoBytes || len(scores) >= 64 {
				return nil, invalidDataset("评分名称、数量或大小无效")
			}
			scores = append(scores, object)
		}
		byKey[object.Key] = object
		if episodeFile.MatchString(relative) {
			indexes = append(indexes, object)
		}
	}
	slices.SortFunc(scores, func(a, b storage.Object) int { return strings.Compare(a.Key, b.Key) })
	infoObject := byKey[location.Prefix+"meta/info.json"]
	taskObject := byKey[location.Prefix+"meta/tasks.parquet"]
	if infoObject.Size <= 0 || taskObject.Size <= 0 {
		return nil, invalidDataset("缺少 meta/info.json 或 meta/tasks.parquet")
	}
	body, err := reader.ReadSmall(ctx, workspaceID, location, infoObject, maxInfoBytes)
	if err != nil {
		return nil, err
	}
	info, cameras, err := parseInfo(body)
	if err != nil {
		return nil, err
	}
	taskNames := make([]string, *info.Tasks)
	if err := validateTasks(ctx, reader, workspaceID, location, taskObject, taskNames); err != nil {
		return nil, err
	}
	members := make([]Record, 0, *info.Episodes)
	for _, object := range indexes {
		body, err := reader.ReadSmall(ctx, workspaceID, location, object, maxIndexBytes)
		if err != nil {
			return nil, err
		}
		remaining := *info.Episodes - int64(len(members))
		err = visitParquet(ctx, body, remaining, func(columns parquetColumns, row parquet.Row) error {
			member, err := episodeFromRow(columns, row, info, cameras, location, byKey, infoObject, taskObject, object)
			if err != nil {
				return err
			}
			if stats, ok := byKey[location.Prefix+"meta/stats.json"]; ok {
				member.Objects = append(member.Objects, stats)
			}
			member.taskNames = taskNames
			member.Scores = scores
			member.Objects = append(member.Objects, scores...)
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
	// 数据分片可能包含连续的多个 Episode，保存分片内偏移供轨迹窗口定位。
	slices.SortFunc(members, func(a, b Record) int { return int(a.Episode.Index - b.Episode.Index) })
	assignShardOffsets(members)
	if len(info.Robot) <= 120 && !strings.ContainsAny(info.Robot, "\r\n\x00") {
		for i := range members {
			members[i].Robot = strings.TrimSpace(info.Robot)
		}
	}
	if err := validateFrameRanges(members, *info.Frames); err != nil {
		return nil, err
	}
	if lang, ok := info.Features[persistentKey]; ok {
		if lang.Type != "language" {
			return nil, invalidDataset("持续语言列声明无效")
		}
		if err := readLanguage(ctx, reader, workspaceID, location, members); err != nil {
			return nil, err
		}
	}
	return members, nil
}

// parseInfo 只允许 SDK 生成的相对路径模板，避免不可信模板参与路径拼接。
func parseInfo(body []byte) (datasetInfo, []string, error) {
	var info datasetInfo
	if err := json.Unmarshal(body, &info); err != nil || info.Version != "v3.0" {
		return info, nil, invalidDataset("meta/info.json 必须声明 LeRobot v3.0")
	}
	if info.FPS <= 0 || info.FPS > 1000 || info.DataPath != dataTemplate {
		return info, nil, invalidDataset("FPS 或分片路径模板无效")
	}
	if info.Episodes == nil || *info.Episodes < 0 || *info.Episodes > MaxEpisodes || info.Frames == nil || *info.Frames < 0 || info.Tasks == nil || *info.Tasks < 0 || *info.Tasks > MaxEpisodes {
		return info, nil, invalidDataset("Episode、任务或帧总数缺失或超限")
	}
	var cameras []string
	for key, feature := range info.Features {
		if feature.Type != "video" {
			continue
		}
		if !ValidCameraKey(key) {
			return info, nil, invalidDataset("相机键不是合法路径段")
		}
		if feature.Info.Depth && (len(feature.Shape) != 3 || feature.Shape[2] != 1 || feature.Info.Unit != "mm" && feature.Info.Unit != "m" || feature.Info.Format != "gray12le") {
			return info, nil, invalidDataset("深度视频须提供单通道 gray12le 和物理单位")
		}
		cameras = append(cameras, key)
	}
	if len(cameras) > 32 || (len(cameras) > 0 || info.VideoPath != "") && info.VideoPath != videoTemplate {
		return info, nil, invalidDataset("相机数量或视频路径模板无效")
	}
	observed := len(cameras) > 0
	for key, f := range info.Features {
		if key == "observation.state" || key == "action" {
			if vectorSize(f) == 0 || (f.Type != "float32" && f.Type != "float64") {
				return info, nil, invalidDataset("状态或动作须为一维 float32 或 float64 向量")
			}
			observed = true
		}
		if strings.HasPrefix(key, "observation.cdr.") {
			if f.Type != "string" || vectorSize(f) != 1 {
				return info, nil, invalidDataset("消息特征须为单个字符串")
			}
			observed = true
		}
	}
	if !observed {
		return info, nil, invalidDataset("缺少相机、状态、动作或消息特征")
	}
	slices.Sort(cameras)
	return info, cameras, nil
}

// vectorSize 核对视频型录制的一维状态和动作向量声明。
func vectorSize(feature feature) int {
	if len(feature.Shape) != 1 || feature.Shape[0] <= 0 || feature.Shape[0] > 4096 {
		return 0
	}
	return feature.Shape[0]
}

// validateTasks 检查 SDK 的 pandas 文本索引及连续的任务 ID，索引只在本次读取中共享。
func validateTasks(ctx context.Context, reader ObjectReader, workspaceID string, location storage.Location, object storage.Object, names []string) error {
	count := int64(len(names))
	body, err := reader.ReadSmall(ctx, workspaceID, location, object, maxIndexBytes)
	if err != nil {
		return err
	}
	var seen int64
	texts := make(map[string]bool, count)
	err = visitParquet(ctx, body, count, func(columns parquetColumns, row parquet.Row) error {
		index := columns.integer(row, "task_index")
		// pandas 的命名与匿名文本索引只能出现一个。
		_, named := columns["task"]
		_, anonymous := columns["__index_level_0__"]
		if named == anonymous {
			return invalidDataset("任务文本索引缺失或存在歧义")
		}
		name := "task"
		if anonymous {
			name = "__index_level_0__"
		}
		text := columns.values(row, name)
		if index < 0 || index >= count || names[index] != "" || len(text) != 1 || text[0].Kind() != parquet.ByteArray || strings.TrimSpace(string(text[0].ByteArray())) == "" {
			return invalidDataset("任务索引或任务文本无效")
		}
		instruction := string(text[0].ByteArray())
		if texts[instruction] {
			return invalidDataset("同一任务文本不能对应多个任务编号")
		}
		texts[instruction] = true
		names[index] = instruction
		seen++
		return nil
	})
	if err != nil {
		return err
	}
	if seen != count {
		return invalidDataset("任务数与 info.json 不一致")
	}
	return nil
}

// episodeFromRow 固定 Episode 关联的索引、轨迹和每个相机的对象修订。
func episodeFromRow(columns parquetColumns, row parquet.Row, info datasetInfo, cameras []string, location storage.Location, byKey map[string]storage.Object, infoObject, tasks, indexObject storage.Object) (Record, error) {
	index := columns.integer(row, "episode_index")
	length := columns.integer(row, "length")
	start := columns.integer(row, "dataset_from_index")
	end := columns.integer(row, "dataset_to_index")
	if index < 0 || index >= *info.Episodes || length <= 0 || length > maxFramesPerEpisode || start < 0 || end <= start || end > *info.Frames || end-start != length {
		return Record{}, invalidDataset("Episode 编号、长度或全局帧范围无效")
	}
	segments, err := readActionSegments(columns, row, float64(length)/info.FPS)
	if err != nil {
		return Record{}, err
	}
	data := shardObject(location.Prefix, "data", ".parquet", columns, row, byKey)
	if data.Size <= 0 {
		return Record{}, invalidDataset("Episode 引用的轨迹分片缺失")
	}
	objects := []storage.Object{indexObject, infoObject, tasks, data}
	episode := Episode{
		Index: index, Length: length, FPS: info.FPS,
		Cameras:        make([]CameraSegment, 0, len(cameras)),
		Tasks:          episodeTaskLabels(columns, row),
		ActionSegments: segments,
	}
	for _, key := range cameras {
		prefix := "videos/" + key
		video := shardObject(location.Prefix, prefix, ".mp4", columns, row, byKey)
		from := columns.number(row, prefix+"/from_timestamp")
		to := columns.number(row, prefix+"/to_timestamp")
		if video.Size <= 0 || !finite(from) || !finite(to) || from < 0 || to <= from {
			return Record{}, invalidDataset("Episode 引用的相机视频缺失或时间范围无效")
		}
		objects = append(objects, video)
		cam := CameraSegment{Key: key, From: from, To: to, Object: video}
		if feature := info.Features[key]; feature.Info.Depth {
			cam.DepthUnit = feature.Info.Unit
		}
		episode.Cameras = append(episode.Cameras, cam)
	}
	annotations, err := readAnnotations(columns, row)
	if err != nil {
		return Record{}, err
	}
	record := Record{
		Episode:     episode,
		Objects:     objects,
		frameStart:  start,
		Annotations: annotations,
	}
	record.trajectory = data
	record.features = info.Features
	record.taskCount = *info.Tasks
	record.Episode.TrajectoryWindow = trajectoryWindow(info.Features)
	return record, nil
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

// shardObject 仅使用合法整数索引；分片无效或不存在时返回空对象。
func shardObject(root, directory, extension string, columns parquetColumns, row parquet.Row, objects map[string]storage.Object) storage.Object {
	chunk := columns.integer(row, directory+"/chunk_index")
	file := columns.integer(row, directory+"/file_index")
	if chunk < 0 || file < 0 || chunk > 999999999 || file > 999999999 {
		return storage.Object{}
	}
	key := fmt.Sprintf("%s%s/chunk-%03d/file-%03d%s", root, directory, chunk, file, extension)
	return objects[key]
}

// validateFrameRanges 检查 Episode 编号与全局帧范围连续，不读取轨迹正文。
func validateFrameRanges(members []Record, total int64) error {
	var next int64
	for i, member := range members {
		if member.Episode.Index != int64(i) || member.frameStart != next {
			return invalidDataset("Episode 索引重复或全局帧范围不连续")
		}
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

// TrainingFiles 返回标准元数据、指令表、轨迹分片和示范的全局起点，隐藏对象排列约定。
func (r Record) TrainingFiles() (storage.Object, storage.Object, storage.Object, int64) {
	return r.Objects[1], r.Objects[2], r.trajectory, r.frameStart
}
