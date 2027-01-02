// 本文件计算去重后的训练资料覆盖分，各项权重相同，不据此推断模型成功率。
package training

import (
	"math"
	"math/bits"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// Quality 以唯一示范为分母，报告五项覆盖、真实置信度的分母及移除的重复副本数。
type Quality struct {
	ReviewRequired int      `json:"review_required"`
	Frames         int64    `json:"frames"`
	SubtaskFrames  int64    `json:"subtask_frames"`
	Total          int      `json:"total"`
	Removed        int      `json:"removed"`
	Camera         int      `json:"camera"`
	State          int      `json:"state"`
	Action         int      `json:"action"`
	Annotated      int      `json:"annotated"`
	Timeline       int      `json:"timeline"`
	Score          int      `json:"score"`
	Confidence     *float64 `json:"confidence"`
	Assessed       int      `json:"assessed"`
}

// observation 只在预检期间持有原始修订和有序来源位图。
type observation struct {
	id       string
	options  []timelineOption
	mask     uint64
	revision string
	facts    dataset.TrainingEvidence
}

// combine 同源副本补充标注覆盖。若有多份样本级置信度，取最保守的声明值。
func (o *observation) combine(e dataset.TrainingEvidence) {
	o.facts.ReviewRequired = o.facts.ReviewRequired || e.ReviewRequired
	o.facts.Camera = e.Camera
	o.facts.State = e.State
	o.facts.Action = e.Action
	o.facts.Annotated = o.facts.Annotated || e.Annotated
	o.facts.Frames = e.Frames
	// 临时记录首个非空来源，冲突由 selectTimelines 在划分前重新计算。
	if !o.facts.Timeline && e.Timeline {
		o.facts.Timeline = true
		o.facts.SubtaskFrames = e.SubtaskFrames
	}
	if e.Confidence != nil && (o.facts.Confidence == nil || *e.Confidence < *o.facts.Confidence) {
		o.facts.Confidence = e.Confidence
	}
}

// score 按选择顺序统计，避免浮点累加顺序造成同参修订漂移。
func score(items []*observation) Quality {
	q := Quality{Total: len(items)}
	var sum float64
	for _, item := range items {
		q.Removed += bits.OnesCount64(item.mask) - 1
		e := item.facts
		q.Frames += e.Frames
		q.SubtaskFrames += e.SubtaskFrames
		if e.ReviewRequired {
			q.ReviewRequired++
		}
		if e.Camera {
			q.Camera++
		}
		if e.State {
			q.State++
		}
		if e.Action {
			q.Action++
		}
		if e.Annotated {
			q.Annotated++
		}
		if e.Timeline {
			q.Timeline++
		}
		if e.Confidence != nil {
			q.Assessed++
			sum += *e.Confidence
		}
	}
	if q.Assessed > 0 {
		average := sum / float64(q.Assessed)
		q.Confidence = &average
	}
	if q.Total > 0 {
		q.Score = int(math.Round(20 * float64(q.Camera+q.State+q.Action+q.Annotated+q.Timeline) / float64(q.Total)))
	}
	return q
}
