// Package artifact 按录制修订与本条实际输入计算节点产物指纹，不访问仓储。
package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
	"github.com/sunqirui1987/pi-las/api/storage"
)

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

// Fingerprint 对有序、类型明确的实际来源做内容标识；同节点内部值由节点定义决定。
func Fingerprint(
	datasetID string,
	snapshot dataset.ResultSnapshot,
	calls map[int]operatortask.EpisodeCall,
	group, steps []entity.WorkflowRunStep,
) (string, error) {
	first := group[0]
	payload := fingerprintPayload{
		Format:        4,
		DataSet:       datasetID,
		Location:      snapshot.Location,
		RecipeID:      first.RecipeID,
		RecipeVersion: first.RecipeVersion,
	}
	// 追加后的实际来源可能是任一输入，不能用主输入代替当前录制的登记。
	if media, ok := snapshot.Media[first.Episode]; ok {
		payload.DataSet = media.DatasetID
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
		for _, inputField := range call.Bindings {
			input := fingerprintInput{
				Source:    inputField.Source,
				Field:     inputField.Identity,
				Path:      inputField.Path,
				Target:    inputField.Field.Path,
				Type:      inputField.Field.Type,
				Transform: inputField.Transform,
				Value:     inputField.Value,
			}
			if inputField.Source == "upstream" {
				value, err := binding.DependencyValue(inputField, call, step, steps, calls)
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
