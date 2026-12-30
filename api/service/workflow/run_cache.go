// 本文件按固定输入识别节点产物，并为局部运行预检所需的已提交结果。
package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// OutputValue 是经过适配器验证后允许在本人回执中展示的字段。
type OutputValue struct {
	Field string `json:"field"`
	Type  string `json:"type"`
	Text  string `json:"text"`
}

// CacheKey 固定缓存的访问范围及一个节点 Episode 的有效输入。
type CacheKey struct {
	Scope       RunScope
	NodeID      string
	Episode     int64
	Fingerprint string
}

// fingerprintInput 描述使用到的来源、已知值及内部执行修订。
type fingerprintInput struct {
	Template  string
	Version   int
	Target    string
	Path      string
	Transform string
	Operator  string
	Execution string
	Source    string
	Field     string
	Output    string
	Type      string
	Value     string
}

// fingerprintPayload 不包含任何仅供展示或调度的字段。
type fingerprintPayload struct {
	Format         int
	DataSet        string
	Location       storage.Location
	SampleID       string
	SampleRevision string
	RecipeID       string
	RecipeVersion  int
	Inputs         []fingerprintInput
}

// fingerprint 对有序、类型明确的实际来源做内容标识；同节点内部值由节点定义决定。
func fingerprint(datasetID string, snapshot dataset.ResultSnapshot, calls map[int]operatortask.EpisodeCall, group, steps []entity.WorkflowRunStep) (string, error) {
	first := group[0]
	payload := fingerprintPayload{
		Format:        3,
		DataSet:       datasetID,
		Location:      snapshot.Location,
		RecipeID:      first.RecipeID,
		RecipeVersion: first.RecipeVersion,
	}
	for _, sample := range snapshot.Samples {
		if sample.Episode.Index == first.Episode {
			payload.SampleID = sample.ID
			payload.SampleRevision = sample.Revision
			break
		}
	}
	if payload.SampleID == "" {
		return "", fmt.Errorf("节点检查点缺少固定样本")
	}
	for _, step := range group {
		if step.Execution == "" {
			return "", nil
		}
		call := calls[step.Position]
		// 没有显式绑定的可选输入同样依赖算子、模板和执行修订。
		payload.Inputs = append(payload.Inputs, fingerprintInput{
			Operator:  step.OperatorID,
			Execution: step.Execution,
			Output:    step.OutputField,
			Template:  call.Template,
			Version:   call.SchemaVersion,
		})
		for _, binding := range call.Bindings {
			input := fingerprintInput{
				Source:    binding.Source,
				Field:     binding.Identity,
				Path:      binding.Path,
				Target:    binding.Field.Path,
				Type:      binding.Field.Type,
				Transform: binding.Transform,
				Value:     binding.Value,
			}
			if binding.Source == "upstream" {
				value, err := worknode.DependencyValue(binding, call, step, steps, calls)
				if err != nil {
					return "", err
				}
				input.Value = string(value)
			}
			payload.Inputs = append(payload.Inputs, input)
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// nodeGroup 返回位置所属的相邻节点 Episode 步骤。
func nodeGroup(steps []entity.WorkflowRunStep, index int) []entity.WorkflowRunStep {
	step := steps[index]
	start, end := index, index+1
	for start > 0 && sameGroup(steps[start-1], step) {
		start--
	}
	for end < len(steps) && sameGroup(steps[end], step) {
		end++
	}
	return steps[start:end]
}

// sameGroup 只把同卡片与同 Episode 的步骤归为一个原子产物。
func sameGroup(a, b entity.WorkflowRunStep) bool {
	return a.NodeID == b.NodeID && a.Episode == b.Episode
}

// findArtifact 只访问同一账号的成功产物，空指纹不可复用。
func (s *RunService) findArtifact(ctx context.Context, scope RunScope, datasetID string, snapshot dataset.ResultSnapshot, calls map[int]operatortask.EpisodeCall, group, steps []entity.WorkflowRunStep) (*entity.WorkflowNodeResult, error) {
	key, err := fingerprint(datasetID, snapshot, calls, group, steps)
	if err != nil || key == "" {
		return nil, err
	}
	return s.repo.FindArtifact(ctx, CacheKey{Scope: scope, NodeID: group[0].NodeID, Episode: group[0].Episode, Fingerprint: key})
}

// applyArtifact 将完整产物引用映射到当前步骤的字段，供预检及事务写入使用。
func applyArtifact(group []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall, result *entity.WorkflowNodeResult) error {
	var fields []OutputValue
	if err := json.Unmarshal(result.Outputs, &fields); err != nil {
		return err
	}
	if len(fields) != len(group) {
		return fmt.Errorf("节点产物字段数量与执行计划不一致")
	}
	for index, step := range group {
		field := fields[index]
		if field.Field != step.OutputField || field.Type != calls[step.Position].Output.Type {
			return fmt.Errorf("节点产物字段与执行计划不一致")
		}
		group[index].ArtifactID = &result.ID
		group[index].Status = runCompleted
		group[index].OutputText = field.Text
	}
	return nil
}

// pinDependencies 仅为实际依赖选择产物；缺少任一 Episode 的上游时整次拒绝。
func (s *RunService) pinDependencies(ctx context.Context, run PreparedRun) error {
	steps := run.steps
	for i := 0; i < len(steps); {
		node := steps[i].NodeID
		if node == run.request.TargetNodeID {
			return nil
		}
		missing := 0
		for i < len(steps) && steps[i].NodeID == node {
			group := nodeGroup(steps, i)
			result, err := s.findArtifact(ctx, run.scope, run.request.DatasetID, run.snapshot, run.calls, group, steps)
			if err != nil {
				return err
			}
			if result == nil {
				missing++
			} else if err := applyArtifact(group, run.calls, result); err != nil {
				return err
			}
			i += len(group)
		}
		if missing > 0 {
			problem := domain.Problem("UPSTREAM_CACHE_MISSING", "target_node_id",
				fmt.Sprintf("上游节点有 %d 条 Episode 尚未计算或输入已变化，请改用「运行至此」", missing))
			problem.NodeID = node
			problem.Affected = missing
			return problem
		}
	}
	return nil
}

// newArtifact 在最后一步完成时生成该 Episode 的完整产物。
func newArtifact(row entity.WorkflowRun, snapshot dataset.ResultSnapshot, calls map[int]operatortask.EpisodeCall, group, steps []entity.WorkflowRunStep, last entity.WorkflowRunStep) (entity.WorkflowNodeResult, error) {
	key, err := fingerprint(row.InputID, snapshot, calls, group, steps)
	if err != nil {
		return entity.WorkflowNodeResult{}, err
	}
	fields := make([]OutputValue, 0, len(group))
	for _, step := range group {
		if step.Position == last.Position {
			step = last
		}
		fields = append(fields, OutputValue{Field: step.OutputField, Type: calls[step.Position].Output.Type, Text: step.OutputText})
	}
	outputs, err := json.Marshal(fields)
	return entity.WorkflowNodeResult{
		WorkspaceID: row.WorkspaceID, ID: domain.ID("out_"), RunID: row.ID,
		NodeID: last.NodeID, Episode: last.Episode, Fingerprint: key, Outputs: outputs, CompletedAt: time.Now().UTC(),
	}, err
}
