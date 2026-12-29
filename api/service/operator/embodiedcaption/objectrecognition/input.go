// 本文件定义场景输入、附加提示词和受理规则。
package objectrecognition

import (
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// input 只接收通用视频字段和交互物品识别的专属参数。
type input struct {
	embodiedcaption.Input
	View string `json:"view"`
}

// promptContext 将本场景输入交给模型，共用提示词边界由视频执行器控制。
func promptContext(data *input) string {
	if data.View == "fixed_camera" {
		return "视频视角：单路固定机位（fixed_camera）。"
	}
	return "视频视角：" + data.View + "。"
}

// validateView 确认模型能按明确的视角解读视频。
func validateView(data *input) error {
	switch data.View {
	case "head_mounted", "dual_wrist", "fixed_camera":
		return nil
	default:
		return domain.Problem("INVALID_INPUT", "view", "请选择 head_mounted、dual_wrist 或 fixed_camera")
	}
}
