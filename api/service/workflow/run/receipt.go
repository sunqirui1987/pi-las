// 本文件读取原发起人的运行历史和画布快照，隐藏私有依赖信息。
package run

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow/artifact"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
)

// View 向原发起人公开状态及成功后的共享结果编号。
type View struct {
	Hidden        bool              `json:"hidden_from_history,omitempty"`
	Inputs        map[string]string `json:"inputs,omitempty"`
	Mode          string            `json:"mode"`
	TargetNodeID  string            `json:"target_node_id,omitempty"`
	Layout        *Layout           `json:"layout,omitempty"`
	ID            string            `json:"run_id"`
	Version       int               `json:"version"`
	Revision      int               `json:"revision"`
	InputID       string            `json:"input_dataset_id"`
	ResultID      string            `json:"result_dataset_id,omitempty"`
	ResultDeleted bool              `json:"result_dataset_deleted,omitempty"`
	Status        string            `json:"status"`
	Code          string            `json:"code,omitempty"`
	StartedAt     time.Time         `json:"started_at"`
	EndedAt       *time.Time        `json:"ended_at,omitempty"`
	Steps         []StepView        `json:"steps,omitempty"`
}

// StepView 只公开已提交的适配结果和安全步骤状态。
type StepView struct {
	Message     string          `json:"message,omitempty"`
	WindowStart float64         `json:"window_start,omitempty"`
	WindowEnd   float64         `json:"window_end,omitempty"`
	Partial     bool            `json:"partial,omitempty"`
	Output      *artifact.Value `json:"output,omitempty"`
	Reused      bool            `json:"reused,omitempty"`
	Position    int             `json:"position"`
	Episode     int64           `json:"episode"`
	NodeID      string          `json:"node_id"`
	NodeName    string          `json:"node_name"`
	OperatorID  string          `json:"operator_id"`
	Status      string          `json:"status"`
	Code        string          `json:"code,omitempty"`
}

// List 返回原发起人在指定流程中的最近运行。
func (s *Service) List(ctx context.Context, id string) ([]View, error) {
	scope, err := scopeForRun(ctx, id, "")
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.List(ctx, scope)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	inputs, err := s.repo.Inputs(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(rows))
	for _, row := range rows {
		view := runView(row, nil, nil)
		view.Inputs = inputs[row.ID]
		views = append(views, view)
	}
	return views, nil
}

// Get 返回原发起人的运行回执及步骤状态。
func (s *Service) Get(ctx context.Context, workflow, id string) (View, error) {
	scope, err := scopeForRun(ctx, workflow, id)
	if err != nil {
		return View{}, err
	}
	row, steps, err := s.repo.Get(ctx, scope)
	if err != nil {
		return View{}, err
	}
	var plan operatortask.WorkflowSnapshot
	if err := json.Unmarshal(row.Snapshot, &plan); err != nil {
		return View{}, err
	}
	view := runView(row, steps, plan.Calls)
	// 直接查询仍保留本人回执，画布和深链据此收起已移除的结果。
	view.Hidden = row.CenterBatch != nil
	layout, err := s.runLayout(ctx, row, plan.ResultSnapshot)
	if err != nil {
		return View{}, err
	}
	inputs, err := s.repo.Inputs(ctx, scope, []string{id})
	if err != nil {
		return View{}, err
	}
	view.Inputs = inputs[id]
	layout.Counts = plan.Counts
	view.Layout = &layout
	return view, nil
}

// runView 从回执中排除原录制和内部任务正文。
func runView(row entity.WorkflowRun, steps []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall) View {
	view := View{
		ID:           row.ID,
		Version:      row.ReleaseVersion,
		Revision:     row.Revision,
		InputID:      row.InputID,
		ResultID:     row.ResultID,
		Mode:         row.Mode,
		TargetNodeID: row.TargetNodeID,
		Status:       row.Status,
		Code:         row.Code,
		StartedAt:    row.StartedAt,
		EndedAt:      row.EndedAt,
	}
	// 全部运行成功时原子发布结果；回执投影会省略已删除的共享结果编号。
	view.ResultDeleted = row.Mode == graph.ModeAll && row.Status == runCompleted && row.ResultID == ""
	for _, step := range steps {
		item := StepView{
			Position:   step.Position,
			Episode:    step.Episode,
			NodeID:     step.NodeID,
			NodeName:   step.NodeName,
			OperatorID: step.OperatorID,
			Status:     step.Status,
			Code:       step.Code,
		}
		if task := step.Task; step.Status == runFailed && task != nil && task.OperatorID == step.OperatorID && task.Code == step.Code {
			item.Message = task.Message
		}
		call := calls[step.Position]
		item.WindowStart = call.WindowStart
		item.WindowEnd = call.WindowEnd
		item.Partial = call.Partial
		if step.Status == runCompleted {
			item.Output = &artifact.Value{
				Field: step.OutputField,
				Type:  call.Output.Type,
				Text:  step.OutputText,
			}
			item.Reused = step.TaskID == nil
		}
		view.Steps = append(view.Steps, item)
	}
	return view
}

// Layout 仅含运行历史所需的快照字段，不包含私有绑定或录制地址。
type Layout struct {
	Counts   map[string]int `json:"counts,omitempty"`
	Nodes    []LayoutNode   `json:"nodes"`
	Edges    []graph.Edge   `json:"edges"`
	Episodes []int64        `json:"episodes"`
}

// LayoutNode 描述画布实例在受理时的名称、位置与节点定义版本。
type LayoutNode struct {
	Kind    string  `json:"kind,omitempty"`
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Version int     `json:"version"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
}

// runLayout 仅对已经通过本人回执查询的不可变编号读取布局。
func (s *Service) runLayout(ctx context.Context, row entity.WorkflowRun, snapshot dataset.ResultSnapshot) (Layout, error) {
	release, err := s.flows.Release(ctx, row.WorkspaceID, row.WorkflowID, row.ReleaseVersion)
	if err != nil {
		return Layout{}, err
	}
	var canvas graph.Canvas
	if err := json.Unmarshal(release.Graph, &canvas); err != nil {
		return Layout{}, err
	}
	view := Layout{
		Nodes:    make([]LayoutNode, 0, len(canvas.Nodes)),
		Edges:    canvas.Edges,
		Episodes: make([]int64, 0, len(snapshot.Samples)),
	}
	for _, node := range canvas.Nodes {
		view.Nodes = append(view.Nodes, LayoutNode{
			Kind:    node.Kind,
			ID:      node.ID,
			Name:    node.Name,
			Version: node.Ref.Version,
			X:       node.X,
			Y:       node.Y,
		})
	}
	for _, sample := range snapshot.Samples {
		view.Episodes = append(view.Episodes, sample.Episode.Index)
	}
	return view, nil
}

// Progress 供批次查询原运行结算状态，按工作台、流程和原发起人复核。
func (s *Service) Progress(ctx context.Context, workflow, id string) (View, error) {
	scope, err := scopeForRun(ctx, workflow, id)
	if err != nil {
		return View{}, err
	}
	row, err := s.repo.Progress(ctx, scope)
	if err != nil {
		return View{}, err
	}
	return runView(row, nil, nil), nil
}
