// 本文件将已发布的交付链编译为固定参数，不读取待保存草稿。
package workflow

import (
	"bytes"
	"encoding/json"
	"strings"
)

// ReadDeliveryPlan 只读取当前离线交付契约，旧模型计划不转成普通计划执行。
func ReadDeliveryPlan(data json.RawMessage) (DeliveryPlan, error) {
	var plan DeliveryPlan
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return DeliveryPlan{}, invalid("plan", "交付计划不再受支持")
	}
	if !validDeliverySteps(plan) {
		return DeliveryPlan{}, invalid("plan", "交付计划不再受支持")
	}
	return plan, nil
}

// DeliveryPlan 固定算子版本、顺序和门槛，不能由上传表单直接声明。
type DeliveryPlan struct {
	ID            string   `json:"workflow_id,omitempty"`
	Version       int      `json:"version,omitempty"`
	Steps         []string `json:"steps"`
	Faces         bool     `json:"faces"`
	Human         bool     `json:"human"`
	MinFrames     int      `json:"min_frames"`
	MinBrightness float64  `json:"min_brightness"`
	MaxRMS        *float64 `json:"max_rms"`
}

// DefaultDelivery 提供历史交付的步骤校验基准。
func DefaultDelivery() DeliveryPlan {
	return DeliveryPlan{MinFrames: 1, Steps: []string{"pi.dataset_read", "pi.normalize", "pi.video_qc", "pi.mask", "pi.features", "pi.accept", "pi.deliver"}}
}

// validDeliverySteps 使用当前白名单，同时验证本地脱敏与人工复核的关系。
func validDeliverySteps(plan DeliveryPlan) bool {
	want := DefaultDelivery().Steps
	if plan.Faces {
		want[3] = "pi.face_mask"
	}
	if plan.Human {
		want = append(want[:len(want)-1], "pi.review", "pi.deliver")
	}
	return strings.Join(want, " ") == strings.Join(plan.Steps, " ") && (!plan.Faces || plan.Human)
}
