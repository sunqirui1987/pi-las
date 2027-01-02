// 本文件读取标准分片内指定的 Episode 轨迹，状态和动作保持 info.json 中的轴序。
package lerobot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Trajectory 按帧号和时间锁定一个窗口，列内的第零项对应 Start。
type Trajectory struct {
	FirstIndex  int64                                 `json:"first_index"`
	TaskIndices []int64                               `json:"task_indices"`
	Tasks       map[int64]string                      `json:"tasks"`
	Events      map[int][]FrameEvent                  `json:"language_events,omitempty"`
	Scores      map[int]map[string]map[string]float64 `json:"scores,omitempty"`
	Robot       string                                `json:"robot_type,omitempty"`
	Schema      map[string]FeatureSpec                `json:"feature_specs"`
	Annotations map[string]map[int]float64            `json:"frame_annotations,omitempty"`
	Start       int                                   `json:"start"`
	Timestamps  []float32                             `json:"timestamps"`
	Features    []TrajectoryFeature                   `json:"features"`
}

// FeatureSpec 保留原录制的特征名、物理类型和形状，不返回对象路径。
type FeatureSpec struct {
	Type  string `json:"dtype"`
	Shape []int  `json:"shape"`
}

// FrameEvent 只属于当前帧，不能沿用到下一帧。
type FrameEvent struct {
	Role    string   `json:"role"`
	Content *string  `json:"content,omitempty"`
	Style   *string  `json:"style,omitempty"`
	Camera  *string  `json:"camera,omitempty"`
	Tools   []string `json:"tool_calls,omitempty"`
}

// TrajectoryFeature 的每一行对应一个轴的连续采样，未解码消息只公开长度。
type TrajectoryFeature struct {
	Units  []string    `json:"units,omitempty"`
	Key    string      `json:"key"`
	Names  []string    `json:"names"`
	Values [][]float32 `json:"values"`
}

// trajectoryKeys 将状态和控制指令分开，扩展消息按键稳定排列。
func trajectoryKeys(features map[string]feature) []string {
	var keys []string
	for _, key := range []string{"observation.state", "action"} {
		if _, ok := features[key]; ok {
			keys = append(keys, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(features)) {
		if strings.HasPrefix(key, "observation.cdr.") {
			keys = append(keys, key)
		}
	}
	return keys
}

// trajectoryWindow 按列宽限制每次响应最多包含约 26 万个数值，纯视频仍需对齐每帧任务和事件。
func trajectoryWindow(features map[string]feature) int {
	width := 0
	for _, key := range trajectoryKeys(features) {
		width += vectorSize(features[key])
	}
	for key, f := range features {
		if strings.HasPrefix(key, "annotation.") && vectorSize(f) == 1 {
			width++
		}
	}
	return min(maxFramesPerEpisode, (1<<18)/(width+3))
}

// trajectoryFields 为封存时声明的轴分配有界空间，禁止按消息里的长度任意扩容。
func trajectoryFields(features map[string]feature, length int) ([]TrajectoryFeature, error) {
	fields := []TrajectoryFeature{}
	for _, key := range trajectoryKeys(features) {
		f := features[key]
		var names []string
		if f.Type == "string" {
			names = []string{"消息大小（字节）"}
		} else if len(f.Names) == 0 || string(f.Names) == "null" {
			for i := range vectorSize(f) {
				names = append(names, key+"."+strconv.Itoa(i))
			}
		} else if err := json.Unmarshal(f.Names, &names); err != nil || len(names) != vectorSize(f) {
			return nil, invalidDataset("轨迹轴名称与元数据不匹配")
		}
		values := make([][]float32, len(names))
		for i := range values {
			values[i] = make([]float32, 0, length)
		}
		fields = append(fields, TrajectoryFeature{Key: key, Names: names, Units: f.Units, Values: values})
	}
	return fields, nil
}

// appendFrame 按固定列宽读取标量或 LIST，拒绝缺列、空值和损坏的帧。
func (f *TrajectoryFeature) appendFrame(values []parquet.Value) error {
	if len(values) != len(f.Values) {
		return invalidDataset("轨迹维度与元数据不匹配")
	}
	for i, v := range values {
		if strings.HasPrefix(f.Key, "observation.cdr.") {
			if v.Kind() != parquet.ByteArray {
				return invalidDataset("消息特征编码无效")
			}
			raw := v.ByteArray()
			decoded := base64.StdEncoding.DecodedLen(len(raw))
			if bytes.HasSuffix(raw, []byte("==")) {
				decoded -= 2
			} else if bytes.HasSuffix(raw, []byte("=")) {
				decoded--
			}
			f.Values[i] = append(f.Values[i], float32(decoded))
			continue
		}
		value := asNumber(v)
		if !finite(value) || math.Abs(value) > math.MaxFloat32 || (v.Kind() != parquet.Float && v.Kind() != parquet.Double) {
			return invalidDataset("轨迹包含无效数值")
		}
		f.Values[i] = append(f.Values[i], float32(value))
	}
	return nil
}

// ReadTrajectory 只读取共享索引所引用的固定文件，单个托管轨迹分片最多 192 MiB。
func (r *Record) ReadTrajectory(ctx context.Context, reader ObjectReader, workspace string, location storage.Location, start int) (Trajectory, error) {
	if start < 0 || start >= int(r.Episode.Length) || r.Episode.TrajectoryWindow <= 0 {
		return Trajectory{}, invalidDataset("轨迹帧范围无效")
	}
	body, err := reader.ReadSmall(ctx, workspace, location, r.trajectory, 192<<20)
	if err != nil {
		return Trajectory{}, err
	}
	file, err := openTable(body)
	if err != nil || file.NumRows() != r.shardLength {
		return Trajectory{}, invalidDataset("轨迹行数与 Episode 不符")
	}
	columns, err := tableColumns(file)
	if err != nil {
		return Trajectory{}, err
	}
	length := min(r.Episode.TrajectoryWindow, int(r.Episode.Length)-start)
	fields, err := trajectoryFields(r.features, length)
	if err != nil {
		return Trajectory{}, err
	}
	result := Trajectory{
		FirstIndex:  r.frameStart + int64(start),
		TaskIndices: make([]int64, 0, length),
		Tasks:       make(map[int64]string),
		Events:      make(map[int][]FrameEvent),
		Robot:       r.Robot,
		Schema:      make(map[string]FeatureSpec, len(r.features)),
		Annotations: make(map[string]map[int]float64),
		Start:       start,
		Features:    fields,
		Timestamps:  make([]float32, 0, length),
	}
	for key, f := range r.features {
		result.Schema[key] = FeatureSpec{Type: f.Type, Shape: f.Shape}
		if strings.HasPrefix(key, "annotation.") && vectorSize(f) == 1 {
			result.Annotations[key] = make(map[int]float64)
		}
	}
	rows := parquet.NewReader(file)
	defer rows.Close()
	if err := rows.SeekToRow(r.shardStart + int64(start)); err != nil {
		return Trajectory{}, invalidDataset("无法定位轨迹起始帧")
	}
	buffer := make([]parquet.Row, 1)
	for i := range length {
		if err := ctx.Err(); err != nil {
			return Trajectory{}, err
		}
		n, err := rows.ReadRows(buffer)
		if n != 1 || err != nil && err != io.EOF {
			return Trajectory{}, invalidDataset("无法读取轨迹帧")
		}
		row := buffer[0]
		stamp := columns.number(row, "timestamp")
		frame := start + i
		wrongEpisode := columns.integer(row, "episode_index") != r.Episode.Index
		wrongFrame := columns.integer(row, "frame_index") != int64(frame) || columns.integer(row, "index") != r.frameStart+int64(frame)
		if wrongEpisode || wrongFrame || !finite(stamp) || !frameTimeMatches(stamp, int64(frame), r.Episode.FPS) {
			return Trajectory{}, invalidDataset("轨迹帧与 Episode 时间轴不一致")
		}
		task := columns.integer(row, "task_index")
		if task < 0 || task >= int64(len(r.taskNames)) {
			return Trajectory{}, invalidDataset("轨迹引用的总任务不存在")
		}
		result.TaskIndices = append(result.TaskIndices, task)
		result.Tasks[task] = r.taskNames[task]
		if _, ok := columns[eventsKey]; ok {
			events, err := instructions(columns, row, eventsKey)
			if err != nil {
				return Trajectory{}, err
			}
			for _, event := range events {
				result.Events[frame] = append(result.Events[frame], FrameEvent{event.role, event.content, event.style, event.camera, event.tools})
			}
		}
		for key, values := range result.Annotations {
			if value, ok := scalar(columns.values(row, key)); ok {
				values[frame] = value
			}
		}
		result.Timestamps = append(result.Timestamps, float32(stamp))
		for j := range result.Features {
			field := &result.Features[j]
			if err := field.appendFrame(columns.values(row, field.Key)); err != nil {
				return Trajectory{}, err
			}
		}
	}
	if len(r.Scores) > 0 {
		result.Scores = make(map[int]map[string]map[string]float64)
		for _, object := range r.Scores {
			body, err := reader.ReadSmall(ctx, workspace, location, object, MaxVideoBytes)
			if err != nil {
				return Trajectory{}, err
			}
			name := strings.TrimSuffix(path.Base(object.Key), ".parquet")
			if err := r.addScores(ctx, &result, name, body); err != nil {
				return Trajectory{}, err
			}
		}
	}
	return result, nil
}

// scalar 只公开单个有限数值，避免将缺值、向量和超出浏览器精度的整数当作标量。
func scalar(values []parquet.Value) (float64, bool) {
	if len(values) != 1 || values[0].IsNull() {
		return 0, false
	}
	v := values[0]
	switch v.Kind() {
	case parquet.Int32:
		return float64(v.Int32()), true
	case parquet.Int64:
		n := v.Int64()
		return float64(n), n > -(1<<53) && n < 1<<53
	default:
		x := asNumber(v)
		return x, finite(x)
	}
}

// addScores 使用原录制的三种帧编号，仅返回窗口内实际存在的数值评分。
func (r *Record) addScores(ctx context.Context, window *Trajectory, name string, body []byte) error {
	var names map[int]string
	return visitParquet(ctx, body, MaxEpisodes*maxFramesPerEpisode, func(cols parquetColumns, row parquet.Row) error {
		if cols.integer(row, "episode_index") != r.Episode.Index {
			return nil
		}
		frame := cols.integer(row, "frame_index")
		if frame < 0 || frame >= r.Episode.Length || cols.integer(row, "index") != r.frameStart+frame {
			return invalidDataset("评分与原始帧号不一致")
		}
		i := int(frame)
		if i < window.Start || i >= window.Start+len(window.Timestamps) {
			return nil
		}
		if window.Scores[i] == nil {
			window.Scores[i] = make(map[string]map[string]float64)
		}
		if _, exists := window.Scores[i][name]; exists {
			return invalidDataset("同一帧的评分重复")
		}
		if names == nil {
			names = make(map[int]string)
			for key, col := range cols {
				if col >= 0 && key != "index" && key != "episode_index" && key != "frame_index" {
					names[col] = key
				}
			}
		}
		values := make(map[string]float64)
		row.Range(func(col int, vs []parquet.Value) bool {
			if key, ok := names[col]; ok {
				if value, ok := scalar(vs); ok {
					values[key] = value
				}
			}
			return true
		})
		window.Scores[i][name] = values
		return nil
	})
}

// TrainingAxes 返回状态与动作的原始轴顺序，缺失时不以其他特征冒充。
func (r Record) TrainingAxes() ([]string, []string, error) {
	fields, err := trajectoryFields(r.features, 0)
	if err != nil {
		return nil, nil, err
	}
	var state, action []string
	for _, f := range fields {
		switch f.Key {
		case "observation.state":
			state = f.Names
		case "action":
			action = f.Names
		}
	}
	return state, action, nil
}

// CameraShape 返回机位的原始尺寸，用于隔离分辨率不同的训练目录。
func (r Record) CameraShape(key string) []int {
	return slices.Clone(r.features[key].Shape)
}

// TrainingUnits 只使用数据源明示的量纲，不推断 ROS 关节或夹爪单位。
func (r Record) TrainingUnits() ([]string, []string) {
	return slices.Clone(r.features["observation.state"].Units), slices.Clone(r.features["action"].Units)
}

// ExportColumns 返回 SDK 原样保留的附加列声明，避免混合导出时缺列或丢失真实标注。
func (r Record) ExportColumns() (json.RawMessage, error) {
	columns := make(map[string]feature)
	for key, field := range r.features {
		switch key {
		case "index", "frame_index", "episode_index", "task_index", "timestamp", "observation.state", "action":
			continue
		}
		if field.Type != "video" {
			columns[key] = field
		}
	}
	if len(columns) == 0 {
		return nil, nil
	}
	return json.Marshal(columns)
}
