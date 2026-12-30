// 验证共享标注的输出形状和写入限制。
package result

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// TestProjectionLimits 以字节计算上限，验证字符串不会被重新解析为对象。
func TestProjectionLimits(t *testing.T) {
	template := operator.WorkflowTemplate{Outputs: []operator.Field{{Type: "string"}}}
	for _, size := range []int{65536, 65537} {
		data := json.RawMessage(`"` + strings.Repeat("a", size) + `"`)
		text, err := Project(template, operatortask.EpisodeCall{}, data)
		if size == 65536 && (err != nil || len(text) != size) || size == 65537 && err == nil {
			t.Fatal("共享标注字节边界不正确", size)
		}
	}
	template.Outputs[0].Type = "object"
	if _, err := Project(template, operatortask.EpisodeCall{}, json.RawMessage(`"{}"`)); err == nil {
		t.Fatal("接受了内容为 JSON 的纯文本")
	}
}

// TestAnnotationLimits 校验单值结果和无法应用的动作轨道。
func TestAnnotationLimits(t *testing.T) {
	var sample dataset.PreviewSample
	var call operatortask.EpisodeCall
	call.Mapping.SingleText = true
	for _, bad := range []string{"?", "[null]", "[]", `["a","b"]`} {
		if _, err := stepOutput(call, []byte(bad)); err == nil {
			t.Error("接受错误单值结果")
		}
	}
	call.Mapping.ActionSegments = true
	if err := Apply(&sample, entity.WorkflowRunStep{OutputText: "bad"}, call); err == nil || len(sample.Annotations) != 0 {
		t.Error("无效动作已发布")
	}
}

// TestOutputValues 校验原生值精度及空值的边界。
func TestOutputValues(t *testing.T) {
	for raw, want := range map[string]string{`""`: "", "false": "false", "[]": "[]", "9007199254740993": "9007199254740993"} {
		value, err := stepOutput(operatortask.EpisodeCall{}, json.RawMessage(raw))
		if err != nil || value != want {
			t.Fatal("结果投影改变了空值、数组或精确数值")
		}
	}
	if _, err := stepOutput(operatortask.EpisodeCall{ResultField: "summary"}, json.RawMessage(`{"summary":null}`)); err == nil {
		t.Fatal("显式 null 不能替代已声明的 JSON 文本")
	}
}
