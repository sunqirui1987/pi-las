// 本文件处理本地交付的人工验收，不向外部服务发送证据。
package dataset

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// ReviewForm 为本次候选修订逐条提交验收决定。
type ReviewForm struct {
	Revision  string   `json:"revision"`
	Action    string   `json:"action"`
	Decisions []string `json:"decisions"`
}

// candidate 只读取验收门槛；原有派生证据仍随候选快照展示。
type candidate struct {
	Eligible bool `json:"eligible"`
}

// countAccepted 拒绝遗漏、未知结论和所有绕过自动门槛的通过决定。
func countAccepted(data []byte, decisions []string) (int, error) {
	var batch []candidate
	if err := json.Unmarshal(data, &batch); err != nil {
		return 0, err
	}
	if len(decisions) != len(batch) || len(batch) == 0 {
		return 0, invalidDataset("请逐条提交验收结论")
	}
	accepted := 0
	for i, choice := range decisions {
		if choice == "ACCEPT" && batch[i].Eligible {
			accepted++
		} else if choice != "REJECT" {
			return 0, invalidDataset("不能放行不合格或未审核的录制")
		}
	}
	return accepted, nil
}

// Decide 只接受当前修订的人工复核，不把空选项视为通过。
func (s *ReleaseService) Decide(ctx context.Context, id string, form ReviewForm) error {
	identity, err := authz.Require(ctx, authz.RegisterDataset)
	if err != nil {
		return err
	}
	row, err := s.jobs.Release(ctx, identity.ProjectID, id)
	if err != nil {
		return err
	}
	if row == nil || row.Revision == "" || row.Revision != form.Revision || row.Status != "REVIEW" {
		return domain.Problem("CONFLICT", "revision", "当前批次已变化，请刷新后处理")
	}
	plan, err := workflow.ReadDeliveryPlan(row.Plan)
	if err != nil {
		return err
	}
	if form.Action != "REVIEW" || !plan.Human {
		return invalidDataset("当前步骤不支持该操作")
	}
	accepted, err := countAccepted(row.Candidate, form.Decisions)
	if err != nil {
		return err
	}
	row.Status = "QUEUED"
	if accepted == 0 {
		row.Status = "REJECTED"
	}
	row.Decisions, err = json.Marshal(form.Decisions)
	if err != nil {
		return err
	}
	return s.jobs.DecideRelease(ctx, *row, "REVIEW")
}

// writeDecisions 重查审核门槛后，为离线导出器提供已确认的候选与结论。
func writeDecisions(root string, row *entity.Release) error {
	var choices []string
	if err := json.Unmarshal(row.Decisions, &choices); err != nil {
		return err
	}
	accepted, err := countAccepted(row.Candidate, choices)
	if err != nil {
		return err
	}
	if accepted == 0 || row.Revision == "" {
		return invalidDataset("审核修订不完整")
	}
	if err := os.WriteFile(filepath.Join(root, "decisions.json"), row.Decisions, 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "review.json"), row.Candidate, 0600)
}

// prepareDelivery 转入待办时不写归档；复核通过后按源修订重建已选子集。
func prepareDelivery(ctx context.Context, root string, row *entity.Release, plan workflow.DeliveryPlan, progress func(string) error) error {
	if err := os.WriteFile(filepath.Join(root, "plan.json"), row.Plan, 0600); err != nil {
		return err
	}
	if len(row.Decisions) > 0 {
		if err := writeDecisions(root, row); err != nil {
			return err
		}
	}
	if err := progress("SDK"); err != nil {
		return err
	}
	if err := runReleaseTool(ctx, root, progress); err != nil {
		return err
	}
	if row.Stage != "ACCEPT" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, "candidate.json"))
	if err != nil {
		return err
	}
	var batch []candidate
	if err := json.Unmarshal(data, &batch); err != nil {
		return err
	}
	row.Candidate = data
	row.Revision = domain.ID("review_")
	row.Status = "REJECTED"
	for _, item := range batch {
		if !item.Eligible {
			continue
		}
		if !plan.Human || len(row.Decisions) > 0 {
			return invalidDataset("交付步骤异常")
		}
		row.Stage = "REVIEW"
		row.Status = "REVIEW"
		break
	}
	return nil
}
