// 本文件按原始输入重建结果并合并本地证据，不信任模型提供的计数或时间。
package annotationquality

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

const (
	pass   = "PASS"
	reject = "REJECT"
	review = "REVIEW"
)

// issue 是模型允许返回的问题字段。
type issue struct {
	Type       string `json:"issue_type"`
	Severity   string `json:"severity"`
	Suggestion string `json:"suggestion"`
}

// finding 的来源与机器码由本地填充。
type finding struct {
	issue
	Source string `json:"source"`
	Code   string `json:"issue_code"`
}

// judgment 仅接受模型对指定审核单元的结论和可见证据。
type judgment struct {
	Index    int     `json:"index"`
	Verdict  string  `json:"verdict"`
	Evidence string  `json:"evidence"`
	Issues   []issue `json:"issues"`
}

// outcome 绑定原始片段和本地计算的最终判定。
type outcome struct {
	*Segment
	Verdict  string    `json:"verdict"`
	Evidence string    `json:"evidence"`
	Issues   []finding `json:"issues"`
}

// metrics 汇总全部叶子片段，待复核不计入通过。
type metrics struct {
	Total    int     `json:"total_segments"`
	Passed   int     `json:"passed_segments"`
	Rejected int     `json:"rejected_segments"`
	Review   int     `json:"review_segments"`
	Rate     float64 `json:"pass_rate"`
	Missing  int     `json:"missing_split_segments"`
}

// auditResult 按模板输出审核依据或本地统计与解读。
type auditResult struct {
	Verdict  string        `json:"verdict,omitempty"`
	Basis    string        `json:"decision_basis,omitempty"`
	Evidence string        `json:"evidence_status,omitempty"`
	Summary  string        `json:"summary"`
	Metrics  *metrics      `json:"metrics,omitempty"`
	Segments []outcome     `json:"segment_results,omitempty"`
	Video    *outcome      `json:"video_result,omitempty"`
	Batch    *batchSummary `json:"batch_report,omitempty"`
	Pose     *poseSummary  `json:"hand_pose_summary,omitempty"`
}

// output 保留平台可识别的执行状态与实际推理用量。
type output struct {
	Template string                       `json:"template_name"`
	Status   string                       `json:"execution_status"`
	Result   auditResult                  `json:"result"`
	Usages   []embodiedcaption.TokenUsage `json:"token_usages,omitempty"`
}

// report 严格区分统计解读与逐项核验，拒绝截断、凭证、重复键和不完整的审核。
func (p *plan) report(reply embodiedcaption.InferenceResult) (json.RawMessage, bool) {
	var raw json.RawMessage
	if !embodiedcaption.DecodeSummary(reply.Summary, &raw) || !validFields(json.NewDecoder(bytes.NewReader(raw))) {
		return nil, false
	}
	result := auditResult{Batch: p.Batch, Pose: p.Pose}
	if p.URL == "" {
		var analysis struct {
			Summary string `json:"summary"`
		}
		if !embodiedcaption.DecodeStrict(raw, &analysis) || !usable(analysis.Summary) {
			return nil, false
		}
		result.Summary = analysis.Summary
	} else if !p.reviewAll(raw, reply.VideoDuration, &result) {
		return nil, false
	}
	out, err := json.Marshal(output{
		Template: p.Template,
		Status:   "completed",
		Result:   result,
		Usages:   reply.TokenUsages,
	})
	return out, err == nil && len(out) <= operator.MaxTaskData
}

// usable 只发布简短、非空的证据文字，不把签名地址带入报告。
func usable(value string) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= 2000 && !strings.Contains(value, "://")
}

// reviewAll 逐个匹配索引，缺失或重复一个片段即拒绝整份报告。
func (p *plan) reviewAll(raw json.RawMessage, duration *float64, result *auditResult) bool {
	var reply struct {
		Reviews []judgment `json:"reviews"`
	}
	count := len(p.Segments)
	if p.Template == videoTemplate {
		count = 1
	}
	if !embodiedcaption.DecodeStrict(raw, &reply) || len(reply.Reviews) != count || duration != nil && *duration <= 0 {
		return false
	}
	rows := make([]outcome, count)
	stats := &metrics{Total: count}
	for _, item := range reply.Reviews {
		i := item.Index - 1
		if i < 0 || i >= count || rows[i].Verdict != "" || !usable(item.Evidence) || item.Issues == nil {
			return false
		}
		if !slices.Contains([]string{pass, reject, review}, item.Verdict) || (item.Verdict == reject) != (len(item.Issues) > 0) {
			return false
		}
		row := outcome{Verdict: item.Verdict, Evidence: item.Evidence, Issues: []finding{}}
		if p.Template != videoTemplate {
			row.Segment = &p.Segments[i]
			p.checkBounds(&row, i, duration)
		}
		for _, problem := range item.Issues {
			if !slices.Contains(p.Checks, problem.Type) || !slices.Contains([]string{"high", "medium", "low"}, problem.Severity) || !usable(problem.Suggestion) {
				return false
			}
			// 客观时序差值只认本地计算，不让模型以文字覆盖。
			if problem.Type == "overlap_or_gap" || problem.Type == "contiguous_timeline" {
				if !row.has(problem.Type) {
					return false
				}
				continue
			}
			row.add(problem, "model")
		}
		rows[i] = row
		switch row.Verdict {
		case reject:
			stats.Rejected++
		case review:
			stats.Review++
		case pass:
			stats.Passed++
		}
		if row.has("missing_split") {
			stats.Missing++
		}
	}
	stats.Rate = float64(stats.Passed) / float64(count)
	if p.Template == videoTemplate {
		result.Video = &rows[0]
	} else {
		result.Metrics = stats
		result.Segments = rows
	}
	result.Evidence = "sufficient"
	if stats.Review > 0 {
		result.Evidence = "insufficient"
	}
	switch {
	case stats.Rejected > 0:
		result.Verdict = reject
		result.Basis = "confirmed_violation"
		result.Summary = "发现已确认的问题，请按证据和修改建议复核。"
	case stats.Review > 0:
		result.Verdict = review
		result.Basis = "insufficient_evidence"
		result.Summary = "画面证据不足，需人工复核。"
	default:
		result.Verdict = pass
		result.Basis = "confirmed_consistent"
		result.Summary = "所选检查项均通过。"
	}
	return true
}

// checkBounds 按原序计算，微秒容差避免小数表达差异制造虚假空隙。
func (p *plan) checkBounds(row *outcome, i int, duration *float64) {
	const tolerance = 0.000001
	if duration != nil && row.End > *duration+tolerance {
		row.add(issue{"boundary_end", "high", "结束时间超过视频时长，请核对源视频。"}, "local")
	}
	if p.Template != timelineTemplate || i == 0 {
		return
	}
	delta := row.Start - p.Segments[i-1].End
	if delta < -tolerance && slices.Contains(p.Checks, "overlap_or_gap") {
		row.add(issue{"overlap_or_gap", "high", "起点早于上一段终点，请核对时间重叠或片段顺序。"}, "local")
	}
	if delta > tolerance && slices.Contains(p.Checks, "contiguous_timeline") {
		row.add(issue{"contiguous_timeline", "medium", "与上一段之间存在空隙，请补标或调整边界。"}, "local")
	}
}

// has 按问题类型去重，同段同一问题只计一次。
func (o *outcome) has(kind string) bool {
	for _, item := range o.Issues {
		if item.Type == kind {
			return true
		}
	}
	return false
}

// add 确认问题优先于模型的通过结论，来源由平台标明。
func (o *outcome) add(item issue, source string) {
	if o.has(item.Type) {
		return
	}
	o.Verdict = reject
	o.Issues = append(o.Issues, finding{issue: item, Source: source, Code: "EMBODIED_AUDIT_" + strings.ToUpper(item.Type)})
}
