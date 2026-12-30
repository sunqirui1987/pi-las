// 本文件只读预检运行规模并固化受理比对值，不提交任务。
package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// Preflight 返回当前授权下的运行规模，无法计算时不返回计数。
type Preflight struct {
	Runnable bool    `json:"runnable"`
	Issues   []Issue `json:"issues"`
	Basis    string  `json:"basis,omitempty"`
	*Estimate
}

// Estimate 表示按窗口展开后的上限，查询及本地处理不计入外发。
type Estimate struct {
	Counts      map[string]int `json:"counts,omitempty"`
	Episodes    int            `json:"episodes"`
	Steps       int            `json:"expanded_steps"`
	Reused      int            `json:"reused_steps"`
	Submissions int            `json:"max_submissions"`
}

// Issue 只返回公开字段与安全原因，首条编号为零时也须保留。
type Issue struct {
	Severity string `json:"severity"`
	Stage    string `json:"stage"`
	Code     string `json:"code"`
	NodeID   string `json:"node_id,omitempty"`
	StepKey  string `json:"step_key,omitempty"`
	Target   string `json:"target,omitempty"`
	First    *int64 `json:"first_episode,omitempty"`
	Count    int    `json:"affected_count,omitempty"`
	Message  string `json:"message"`
}

// Preflight 与直接受理共享 Prepare，认证失败、资源冲突及依赖故障仍走现有错误映射。
func (s *Service) Preflight(ctx context.Context, id string, input Request) (Preflight, error) {
	prepared, err := s.Prepare(ctx, id, input)
	if err != nil {
		var problem *domain.Error
		if !errors.As(err, &problem) {
			return Preflight{}, err
		}
		switch problem.Code {
		case "INVALID_GRAPH", "DATASET_LIMIT", "VIDEO_TOO_LONG", "UPSTREAM_CACHE_MISSING", "NO_ALLOWED_ROUTE":
			issue := Issue{
				Severity: "blocking",
				Stage:    "compile",
				Code:     problem.Code,
				NodeID:   problem.NodeID,
				StepKey:  problem.StepKey,
				Target:   problem.Field,
				First:    problem.Episode,
				Count:    problem.Affected,
				Message:  problem.Message,
			}
			return Preflight{Issues: []Issue{issue}}, nil
		default:
			return Preflight{}, err
		}
	}
	result := Preflight{
		Runnable: true,
		Basis:    prepared.basis,
		Issues:   []Issue{},
		Estimate: &Estimate{
			Counts:   prepared.counts,
			Episodes: len(prepared.snapshot.Samples),
			Steps:    len(prepared.steps),
		},
	}
	seen := make(map[string]int)
	for _, step := range prepared.steps {
		call := prepared.calls[step.Position]
		if step.Status == runCompleted {
			result.Reused++
			continue
		}
		if call.External != "" {
			result.Submissions++
		}
		if call.Partial {
			continue
		}
		for _, binding := range call.Bindings {
			if binding.Position == 0 {
				continue
			}
			key := step.NodeID + "/" + call.Key + ":" + binding.Field.Path
			if index, ok := seen[key]; ok {
				result.Issues[index].Count++
				continue
			}
			seen[key] = len(result.Issues)
			result.Issues = append(result.Issues, Issue{
				Severity: "runtime",
				Stage:    "assemble",
				Code:     "DYNAMIC_INPUT",
				NodeID:   step.NodeID,
				StepKey:  call.Key,
				Target:   binding.Field.Path,
				First:    &step.Episode,
				Count:    1,
				Message:  binding.Field.Label + "将在取得本条上游结果后再次校验",
			})
		}
	}
	return result, nil
}

// freeze 在预检和受理时使用相同的编码及预算。摘要只用于比较，不能代替权限或事务内复核。
func (p *Prepared) freeze() error {
	p.plan = operatortask.WorkflowSnapshot{
		ResultSnapshot: p.snapshot,
		Calls:          p.calls,
		Counts:         p.counts,
		Parents:        p.parents,
		Actions:        p.actions,
		Parallelism:    max(1, p.request.Parallelism),
		ResumeID:       p.request.ResumeID,
	}
	payload, err := json.Marshal(p.plan)
	if err != nil {
		return err
	}
	if len(payload) > 32<<20 {
		return domain.Problem("DATASET_LIMIT", "dataset_id", "运行计划过大，请分批处理")
	}
	p.payload = payload
	request := p.request
	request.Basis = ""
	identity, err := json.Marshal(struct {
		Scope   Scope
		Request Request
	}{p.scope, request})
	if err != nil {
		return err
	}
	digest := sha256.New()
	digest.Write(identity)
	digest.Write(payload)
	p.basis = hex.EncodeToString(digest.Sum(nil))
	if p.request.Basis != "" && p.request.Basis != p.basis {
		return domain.Problem("CONFLICT", "basis", "输入或执行依赖已变化，请刷新预检后重试")
	}
	return nil
}
