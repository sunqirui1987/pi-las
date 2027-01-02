// 本文件负责 LeRobot 的持续语言列。单帧事件随原帧保留，不参与动作主轨的更新。
package lerobot

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/parquet-go/parquet-go"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const eventsKey = "language_events"
const persistentKey = "language_persistent"

// instruction 表示一条持续语言记录，空文本和空工具列表保留原有语义。
type instruction struct {
	role    string
	content *string
	style   *string
	camera  *string
	start   float64
	tools   []string
}

// textAt 读取一个可空的语言字段，空值和空字符串相互独立。
func textAt(values []parquet.Value, i int) (*string, error) {
	if len(values) == 0 || i < len(values) && values[i].IsNull() {
		return nil, nil
	}
	if i >= len(values) || values[i].Kind() != parquet.ByteArray {
		return nil, invalidDataset("语言列文本类型不正确")
	}
	v := string(values[i].ByteArray())
	return &v, nil
}

// instructions 按列表的重复层级还原记录，保留同一条记录下的多次工具调用。
func instructions(cols parquetColumns, row parquet.Row, key string) ([]instruction, error) {
	prefix := key + "/"
	roles := cols.values(row, prefix+"role")
	stamps := cols.values(row, prefix+"timestamp")
	invalid := invalidDataset("持续语言记录结构或时间无效")
	if len(roles) == 0 || key == persistentKey && len(roles) != len(stamps) || len(roles) > 4096 {
		return nil, invalid
	}
	if len(roles) == 1 && roles[0].IsNull() {
		return nil, nil
	}
	fields := []string{"content", "style", "camera"}
	result := make([]instruction, len(roles))
	for i, v := range roles {
		item := &result[i]
		if key == persistentKey {
			item.start = asNumber(stamps[i])
		}
		if v.Kind() != parquet.ByteArray || !finite(item.start) || item.start < 0 {
			return nil, invalid
		}
		item.role = string(v.ByteArray())
	}
	for j, key := range fields {
		values := cols.values(row, prefix+key)
		for i := range result {
			value, err := textAt(values, i)
			if err != nil {
				return nil, err
			}
			item := &result[i]
			switch j {
			case 0:
				item.content = value
			case 1:
				item.style = value
			case 2:
				item.camera = value
			}
		}
	}
	pos := -1
	for _, v := range cols.values(row, prefix+"tool_calls") {
		if v.RepetitionLevel() < 2 {
			pos++
		}
		if pos < 0 || pos >= len(result) {
			return nil, invalid
		}
		if !v.IsNull() {
			if v.Kind() != parquet.ByteArray || !json.Valid(v.ByteArray()) {
				return nil, invalid
			}
			result[pos].tools = append(result[pos].tools, string(v.ByteArray()))
		}
	}
	return result, nil
}

// subtaskSegments 以指令起点和下一个起点生成可编辑的观察区间，原始动作数值保持独立。
func subtaskSegments(items []instruction, duration float64) ([]ActionSegment, error) {
	var result []ActionSegment
	for _, item := range items {
		if item.style == nil || *item.style != "subtask" {
			continue
		}
		if item.content == nil || strings.TrimSpace(*item.content) == "" || len(*item.content) > maxActionDescriptionBytes || item.start >= duration || len(result) >= maxActionSegments {
			return nil, invalidDataset("子任务的内容、起点或数量无效")
		}
		if n := len(result); n > 0 {
			if result[n-1].Start >= item.start {
				return nil, invalidDataset("子任务生效起点必须严格递增")
			}
			result[n-1].End = item.start
		}
		result = append(result, ActionSegment{Start: item.start, End: duration, Subtask: *item.content})
	}
	return result, nil
}

// reconcileSubtasks 官方指令与动作扩展同时出现时必须指向相同的帧和文本。
func reconcileSubtasks(ep *Episode, items []instruction) error {
	steps, err := subtaskSegments(items, float64(ep.Length)/ep.FPS)
	if err != nil {
		return err
	}
	if ep.ActionSegments == nil {
		ep.ActionSegments = steps
	}
	n := 0
	for _, action := range ep.ActionSegments {
		if action.Subtask == "" {
			continue
		}
		start := StartFrame(action.InstructionStart(), ep.FPS, ep.Length)
		if n >= len(steps) || action.Subtask != steps[n].Subtask || start != StartFrame(steps[n].Start, ep.FPS, ep.Length) ||
			StartFrame(action.Start, ep.FPS, ep.Length) >= StartFrame(action.End, ep.FPS, ep.Length) {
			return invalidDataset("子任务与动作标注的指令或生效帧不一致")
		}
		n++
	}
	if n != len(steps) {
		return invalidDataset("子任务与动作标注数量不一致")
	}
	return nil
}

// readLanguage 只对声明语言的分片读取一次，核对每帧共享的子任务列表。
func readLanguage(ctx context.Context, reader ObjectReader, workspace string, location storage.Location, records []Record) error {
	for object, group := range NewFrameIndex(records) {
		body, err := reader.ReadSmall(ctx, workspace, location, object, MaxVideoBytes)
		if err != nil {
			return err
		}
		var pos int
		var frame int64
		var previous []instruction
		var stamps []float64
		err = visitParquet(ctx, body, group[0].shardLength, func(cols parquetColumns, row parquet.Row) error {
			if pos >= len(group) || cols.integer(row, "episode_index") != group[pos].Episode.Index {
				return invalidDataset("语言与示范编号不一致")
			}
			ep := &group[pos].Episode
			items, err := instructions(cols, row, persistentKey)
			if err != nil {
				return err
			}
			if frame == 0 {
				previous = items
				stamps = stamps[:0]
			} else if !reflect.DeepEqual(previous, items) {
				return invalidDataset("同一示范的子任务列表不一致")
			}
			stamp := cols.number(row, "timestamp")
			if !frameTimeMatches(stamp, frame, ep.FPS) || (frame > 0 && stamp <= stamps[frame-1]) {
				return invalidDataset("语言帧时间戳无效")
			}
			stamps = append(stamps, stamp)
			frame++
			if frame == ep.Length {
				// 官方 active_at 按帧表实际时间查找。把起点换回编辑器使用的帧网格，避免漂移一帧。
				for i := range previous {
					item := &previous[i]
					if item.style != nil && *item.style == "subtask" {
						item.start = float64(sort.SearchFloat64s(stamps, item.start)) / ep.FPS
					}
				}
				if err := reconcileSubtasks(ep, previous); err != nil {
					return err
				}
				frame = 0
				pos++
			}
			return nil
		})
		if err != nil {
			return err
		}
		if pos != len(group) {
			return invalidDataset("示范语言帧数不符")
		}
	}
	return nil
}

// languageNode 采用可空文本与嵌套 JSON 工具调用列表，外层一项对应一条持续指令。
func languageNode(persistent bool) parquet.Node {
	fields := parquet.Group{
		"role":       parquet.String(),
		"style":      parquet.Optional(parquet.String()),
		"content":    parquet.Optional(parquet.String()),
		"camera":     parquet.Optional(parquet.String()),
		"tool_calls": parquet.Optional(parquet.List(parquet.JSON())),
	}
	if persistent {
		fields["timestamp"] = parquet.Leaf(parquet.FloatType)
	}
	return parquet.List(fields)
}

// appendLanguage 将某一叶列按标准 LIST 的定义层级写入目标行。
func appendLanguage(row parquet.Row, items []instruction, name string, col int) parquet.Row {
	if len(items) == 0 {
		return append(row, parquet.NullValue().Level(0, 0, col))
	}
	for i, item := range items {
		rep := min(i, 1)
		var text *string
		switch name {
		case "role":
			row = append(row, parquet.ByteArrayValue([]byte(item.role)).Level(rep, 1, col))
			continue
		case "timestamp":
			row = append(row, parquet.FloatValue(float32(item.start)).Level(rep, 1, col))
			continue
		case "style":
			text = item.style
		case "content":
			text = item.content
		case "camera":
			text = item.camera
		case "tool_calls":
			if len(item.tools) > 0 {
				for _, v := range item.tools {
					row = append(row, parquet.ByteArrayValue([]byte(v)).Level(rep, 3, col))
					rep = 2
				}
				continue
			}
		}
		if text == nil {
			row = append(row, parquet.NullValue().Level(rep, 1, col))
		} else {
			row = append(row, parquet.ByteArrayValue([]byte(*text)).Level(rep, 2, col))
		}
	}
	return row
}

// HasSubtasks 判断该目录是否需要新建持续语言列。原有语言即使清空也保留声明。
func HasSubtasks(labels map[int64]Labels) bool {
	for _, label := range labels {
		for _, segment := range label.Actions {
			if segment.Subtask != "" {
				return true
			}
		}
	}
	return false
}

// instructionTimes 广播前只预读索引与时间三列，每段只保留一个原始时间戳。
func instructionTimes(ctx context.Context, file *parquet.File, labels map[int64]Labels) (map[int64]map[int]float64, error) {
	times := make(map[int64]map[int]float64)
	if !HasSubtasks(labels) {
		return times, nil
	}
	projected := parquet.Group{}
	for _, field := range file.Schema().Fields() {
		switch field.Name() {
		case "episode_index", "frame_index", "timestamp":
			projected[field.Name()] = field
		}
	}
	if len(projected) != 3 {
		return nil, invalidDataset("缺少语言帧索引或时间戳")
	}
	schema := parquet.NewSchema(file.Schema().Name(), projected)
	conversion, err := parquet.Convert(schema, file.Schema())
	if err != nil {
		return nil, invalidDataset("无法读取语言帧时间")
	}
	cols := parquetColumns{}
	for i, path := range schema.Columns() {
		cols[path[0]] = i
	}
	for _, group := range file.RowGroups() {
		err = visitGroup(ctx, parquet.ConvertRowGroup(group, conversion), cols, func(c parquetColumns, row parquet.Row) error {
			id := c.integer(row, "episode_index")
			label, ok := labels[id]
			if !ok || label.FPS <= 0 {
				return invalidDataset("缺少示范标注或帧率")
			}
			starts := times[id]
			if starts == nil {
				starts = map[int]float64{}
				times[id] = starts
				for _, step := range label.Actions {
					if step.Subtask != "" {
						starts[StartFrame(step.InstructionStart(), label.FPS, label.Length)] = -1
					}
				}
			}
			frame := c.integer(row, "frame_index")
			if _, want := starts[int(frame)]; want {
				stamp := c.number(row, "timestamp")
				if stamp < 0 || !frameTimeMatches(stamp, frame, label.FPS) {
					return invalidDataset("子任务生效帧时间戳无效")
				}
				starts[int(frame)] = stamp
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return times, nil
}

// AnnotatedFrames 按每条示范的实际帧时间重建持续子任务，其余列按原始嵌套层级复制。
func AnnotatedFrames(ctx context.Context, body []byte, labels map[int64]Labels) ([]byte, error) {
	file, err := openTable(body)
	if err != nil {
		return nil, invalidDataset("帧表无法读取")
	}
	group := parquet.Group{}
	for _, field := range file.Schema().Fields() {
		group[field.Name()] = field
	}
	_, hadLanguage := group[persistentKey]
	if !hadLanguage && !HasSubtasks(labels) {
		return body, nil
	}
	times, err := instructionTimes(ctx, file, labels)
	if err != nil {
		return nil, err
	}
	group[persistentKey] = languageNode(true)
	_, hadEvents := group[eventsKey]
	if hadEvents {
		group[eventsKey] = languageNode(false)
	}
	schema := parquet.NewSchema(file.Schema().Name(), group)
	paths := schema.Columns()
	src := make([]int, len(paths))
	for i, path := range paths {
		if path[0] != persistentKey && path[0] != eventsKey {
			leaf, ok := file.Schema().Lookup(path...)
			if !ok {
				return nil, invalidDataset("帧表字段无法映射")
			}
			src[i] = leaf.ColumnIndex
		}
	}
	var buf bytes.Buffer
	w := parquet.NewWriter(&buf, schema)
	var items []instruction
	fields := make([][]parquet.Value, len(file.Schema().Columns()))
	err = visitParquet(ctx, body, file.NumRows(), func(cols parquetColumns, row parquet.Row) error {
		if cols.integer(row, "frame_index") == 0 {
			items = nil
			if hadLanguage {
				original, err := instructions(cols, row, persistentKey)
				if err != nil {
					return err
				}
				for _, item := range original {
					if item.style == nil || *item.style != "subtask" {
						items = append(items, item)
					}
				}
			}
			id := cols.integer(row, "episode_index")
			label, ok := labels[id]
			if !ok || label.FPS <= 0 {
				return invalidDataset("缺少示范标注或帧率")
			}
			style := "subtask"
			last := -1
			for _, step := range label.Actions {
				if step.Subtask == "" {
					continue
				}
				start := StartFrame(step.InstructionStart(), label.FPS, label.Length)
				stamp, exists := times[id][start]
				if !exists || stamp < 0 || start <= last || StartFrame(step.Start, label.FPS, label.Length) >= StartFrame(step.End, label.FPS, label.Length) {
					return invalidDataset("子任务起点冲突或没有覆盖实际帧")
				}
				last = start
				items = append(items, instruction{role: "assistant", style: &style, content: &step.Subtask, start: stamp})
			}
			slices.SortStableFunc(items, compareInstructions)
		}
		row.Range(func(i int, values []parquet.Value) bool {
			fields[i] = values
			return true
		})
		var events []instruction
		if hadEvents {
			var err error
			events, err = instructions(cols, row, eventsKey)
			if err != nil {
				return err
			}
		}
		var out parquet.Row
		for i, path := range paths {
			if path[0] == eventsKey {
				out = appendLanguage(out, events, path[3], i)
				continue
			}
			if path[0] == persistentKey {
				out = appendLanguage(out, items, path[3], i)
				continue
			}
			for _, v := range fields[src[i]] {
				out = append(out, v.Level(v.RepetitionLevel(), v.DefinitionLevel(), i))
			}
		}
		_, err := w.WriteRows([]parquet.Row{out})
		if buf.Len() > MaxVideoBytes {
			return invalidDataset("语言帧表分片过大")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, invalidDataset("帧表写入失败")
	}
	if buf.Len() > MaxVideoBytes {
		return nil, invalidDataset("语言帧表分片过大")
	}
	return buf.Bytes(), nil
}

// compareInstructions 保持时间相同时不同语言样式的稳定顺序。
func compareInstructions(a, b instruction) int {
	return cmp.Compare(a.start, b.start)
}

// StartFrame 返回不早于起点的首帧，容纳官方 float32 时间戳的舍入误差。
func StartFrame(start, fps float64, length int64) int {
	return sort.Search(int(length), func(i int) bool {
		return float64(i)/fps >= start || float64(float32(float64(i)/fps)) == start
	})
}
