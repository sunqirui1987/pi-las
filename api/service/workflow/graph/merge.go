// 本文件只处理已授权的录制清单。合并节点改变依赖和样本归属，不创建算子任务。
package graph

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// Data 保存本次运行的统一序号和每个节点真正需要处理的子集。
type Data struct {
	Counts  map[string]int
	Output  dataset.WorkflowInput
	Samples map[string][]dataset.PreviewSample
	Parents map[string][]string
	Actions map[int64]string
}

// record 区分媒体的原始出处、当前登记的播放序号和本轮写主轨的节点。
type record struct {
	sample dataset.PreviewSample
	media  dataset.MediaInput
	writer string
}

// Resolve 按拓扑逐路验证样本身份。先固定最终序号，再将每条分支映射到同一运行空间。
func (p *Plan) Resolve(ids map[string]string, inputs map[string]dataset.ResultSnapshot) (Data, error) {
	branches := map[string][]record{}
	last := map[string][]string{}
	output := dataset.WorkflowInput{
		Media:          map[int64]dataset.MediaInput{},
		ResultSnapshot: dataset.ResultSnapshot{Sources: map[string]storage.Location{}},
	}
	data := Data{
		Counts:  make(map[string]int, len(p.order)),
		Samples: map[string][]dataset.PreviewSample{},
		Parents: map[string][]string{},
		Actions: map[int64]string{},
	}
	for _, id := range p.order {
		n := p.nodes[id]
		parents := p.parents[id]
		if n.Kind == InputNode {
			branches[id] = loadInput(&output, ids[id], inputs[id])
			continue
		}
		for _, up := range parents {
			for _, dependency := range last[up] {
				if !slices.Contains(last[id], dependency) {
					last[id] = append(last[id], dependency)
				}
			}
		}
		if id == OutputNode || n.Kind == Join || n.Kind == Append {
			primary := n.Primary
			if id == OutputNode {
				primary = p.primary
			}
			rows, err := p.combine(id, parents, branches, n.Kind, primary)
			if err != nil {
				return Data{}, err
			}
			branches[id] = rows
			continue
		}
		branches[id] = slices.Clone(branches[parents[0]])
		if p.actions[id] {
			for i := range branches[id] {
				branches[id][i].writer = id
			}
		}
		data.Parents[id] = last[id]
		last[id] = []string{id}
	}
	slices.SortFunc(output.Bindings, func(a, b dataset.InputRevision) int { return strings.Compare(a.ID, b.ID) })

	for id, rows := range branches {
		data.Counts[id] = len(rows)
	}
	positions := data.numberOutput(&output, branches[p.target])

	for _, node := range p.Work {
		for _, row := range branches[node.ID] {
			sample := row.sample
			sample.Episode.Index = positions[sample.ID]
			data.Samples[node.ID] = append(data.Samples[node.ID], sample)
		}
	}
	data.Output = output
	return data, nil
}

// loadInput 分开记录原始视频来源与本次获准读取的数据集编号，不在输入上改写索引。
func loadInput(output *dataset.WorkflowInput, id string, snapshot dataset.ResultSnapshot) []record {
	output.Bindings = append(output.Bindings, dataset.FreezeInput(id, snapshot))
	rows := make([]record, 0, len(snapshot.Samples))
	for _, sample := range snapshot.Samples {
		media := dataset.MediaInput{DatasetID: id, Episode: sample.Episode.Index}
		origin := dataset.Origin{DatasetID: id, Episode: media.Episode}
		location := snapshot.Location
		if sample.Origin != nil {
			origin = *sample.Origin
			location = snapshot.Sources[origin.SourceKey]
		}
		// 换绑不会改变登记编号。为旧结果和新输入分别分配位置，避免后写覆盖。
		origin.SourceKey = origin.DatasetID
		for version := 2; ; version++ {
			previous, exists := output.Sources[origin.SourceKey]
			if !exists || previous == location {
				break
			}
			origin.SourceKey = fmt.Sprintf("%s~%d", origin.DatasetID, version)
		}
		output.Sources[origin.SourceKey] = location
		sample.Origin = &origin
		rows = append(rows, record{sample: sample, media: media})
	}
	return rows
}

// numberOutput 同源结果可来自多份登记，发布时只保留实际承担媒体读取的来源。
// 跨目录追加使用连续输出序号，原单目录仍使用录制索引中的编号。
func (data *Data) numberOutput(output *dataset.WorkflowInput, rows []record) map[string]int64 {
	sources := map[string]storage.Location{}
	for _, row := range rows {
		source := row.sample.Origin.SourceKey
		sources[source] = output.Sources[source]
	}
	output.Sources = sources
	positions := map[string]int64{}
	for i, row := range rows {
		sample := row.sample
		episode := int64(i)
		if len(output.Sources) == 1 {
			output.Location = output.Sources[sample.Origin.SourceKey]
			episode = sample.Origin.Episode
			sample.Origin = nil
		}
		sample.Episode.Index = episode
		positions[sample.ID] = episode
		output.Media[episode] = row.media
		data.Actions[episode] = row.writer
		output.Samples = append(output.Samples, sample)
	}
	if len(output.Sources) == 1 {
		output.Sources = nil
	}

	return positions
}

// combine 要求追加的各路完全不相交，汇合的各路必须严格对应，绝不按行号猜测。
func (p *Plan) combine(id string, parents []string, branches map[string][]record, kind, primary string) ([]record, error) {
	if primary != "" && !slices.Contains(parents, primary) {
		return nil, graphError(id, "主时间线来源已断开，请重新选择")
	}
	if kind == Append {
		seen := map[string]bool{}
		var rows []record
		for i, parent := range parents {
			for _, row := range branches[parent] {
				if seen[row.sample.ID] {
					return nil, graphError(id, fmt.Sprintf("第 %d 路的 Episode %d 与前面重复。同一批录制请使用合并标注", i+1, row.sample.Episode.Index))
				}
				seen[row.sample.ID] = true
				rows = append(rows, row)
				if len(rows) > dataset.MaxWorkflowEpisodes {
					return nil, domain.Problem("DATASET_LIMIT", "inputs", "追加后超过 1000 条录制，请分批处理")
				}
			}
		}
		return rows, nil
	}
	first := parents[0]
	if primary != "" {
		parents = slices.Clone(parents)
		i := slices.Index(parents, primary)
		parents[0], parents[i] = parents[i], parents[0]
	}
	rows := slices.Clone(branches[parents[0]])
	if len(parents) == 1 {
		return rows, nil
	}
	byID := map[string]int{}
	for i, row := range rows {
		byID[row.sample.ID] = i
	}
	for _, parent := range parents[1:] {
		other := branches[parent]
		if len(rows) != len(other) {
			return nil, graphError(id, fmt.Sprintf("录制条数不一致（%d 条和 %d 条）。独立批次请先追加数据集", len(rows), len(other)))
		}
		for _, row := range other {
			index, ok := byID[row.sample.ID]
			if !ok {
				return nil, graphError(id, "两路录制不同，请核对来源。独立批次请先追加数据集")
			}
			current := &rows[index]
			if current.sample.Revision != row.sample.Revision {
				return nil, graphError(id, fmt.Sprintf("Episode %d 的录制修订不同，请刷新输入", row.sample.Episode.Index))
			}
			if err := p.mergeRecord(id, current, row, primary != ""); err != nil {
				return nil, err
			}
		}
	}
	if first != parents[0] {
		// 主轨选择不改变第一路的录制顺序。
		ordered := make([]record, len(rows))
		for i, row := range branches[first] {
			ordered[i] = rows[byID[row.sample.ID]]
		}
		return ordered, nil
	}
	return rows, nil
}

// mergeRecord 同一来源的公共标注只收一次，独立主轨必须指定胜出来源。
func (p *Plan) mergeRecord(id string, dst *record, src record, selected bool) error {
	if !selected {
		if dst.writer == "" && src.writer != "" {
			dst.writer = src.writer
		}
		// 两路共享同一初标时，只有一侧复标就沿用该侧，两次独立复标才要求选择。
		conflict := dst.writer != "" && src.writer != "" && dst.writer != src.writer
		if conflict && p.depends(src.writer, dst.writer, map[string]bool{}) {
			dst.writer = src.writer
			conflict = false
		}
		if conflict && p.depends(dst.writer, src.writer, map[string]bool{}) {
			conflict = false
		}
		previous := dst.writer == "" && (dst.sample.TimelineCleared != src.sample.TimelineCleared || !reflect.DeepEqual(dst.sample.Episode.ActionSegments, src.sample.Episode.ActionSegments))
		if conflict || previous {
			problem := domain.Problem("INVALID_GRAPH", "primary", "两路动作时间线不同，请选择主时间线来源")
			problem.NodeID = id
			return problem
		}
	}
	existing := map[string]dataset.Annotation{}
	for _, ann := range dst.sample.Annotations {
		existing[ann.ID] = ann
	}
	dst.sample.Annotations = slices.Clone(dst.sample.Annotations)
	for _, ann := range src.sample.Annotations {
		if old, exists := existing[ann.ID]; exists {
			if old != ann && selected && ann.ID == dst.sample.PrimaryAction && ann.ID == src.sample.PrimaryAction {
				// 同一动作经过两次校对时以显式选择的分支为准，保留另一分支的其他输出。
				continue
			}
			if old != ann {
				return graphError(id, "同一标注有不同的校对内容，请重新选择来源")
			}
			continue
		}
		dst.sample.Annotations = append(dst.sample.Annotations, ann)
	}
	return nil
}
