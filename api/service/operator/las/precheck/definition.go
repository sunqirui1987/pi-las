// Package precheck 声明具身数据预检的公开契约与执行依赖。
package precheck

import (
	_ "embed"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// ID 是平台与 LAS 共用的算子编号。
const ID = "las_embodied_precheck"

//go:embed examples/input.json
var inputExample string

//go:embed examples/output.json
var outputExample string

// Definition 提供具身数据预检的接入说明、测试输入和回执示例。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		TaskSummary: operator.TaskSummary{
			ID:          ID,
			Name:        "具身数据预检",
			Category:    "火山数据湖",
			Icon:        "precheck",
			Description: "采集、标注和训练前，检查视频画质、鱼眼视角、手部活动、花屏和多视角时序，定位异常区间。支持自定义视觉规则，CSV 格式的 IMU 数据可单独检查或与视频同批检查。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: "普通视频或 MCAP 每个最多 10 GiB，IMU CSV 每个最多 100 MiB。支持公网 HTTP、HTTPS 或 TOS 地址。Submit 60 次/分钟，Poll 120 次/分钟，并发 10。",
			Parameters: []operator.Parameter{
				{
					Name:        "inputs",
					Type:        "object[]",
					Required:    true,
					Description: "输入 ID 唯一。input_video 用 video_uri，input_imu 用 imu_uri，input_text 用 text。MCAP 指定 format=mcap。",
				},
				{
					Name:        "views",
					Type:        "object[]",
					Description: "多视频或 MCAP 必填，video 引用输入 ID，MCAP 还需 topic。",
				},
				{
					Name:        "interval_seconds",
					Type:        "object[]",
					Description: "原视频上的 start、end（秒），区间不能重叠。省略时检查全片。",
				},
				{
					Name:        "preset_checks",
					Type:        "object[]",
					Description: "默认 video_basic_v2。纯 IMU 仅选 imu_quality。仅自定义检查时传 []。",
				},
				{
					Name:        "custom_checks",
					Type:        "object[]",
					Description: "自定义视觉规则组，需管理员配置 Ark API Key。每组提供 type 和含 name、query 的 options。",
				},
				{
					Name:        "media_resolution",
					Type:        "string",
					Description: "可选 low、medium、high、xhigh，默认 medium。",
				},
			},
		},
		TaskOutput: operator.TaskOutput{
			OutputHint: "查看 preset_checks 和 custom_checks 中的检查项状态及异常时间区间。任务完成并不代表所有检查通过。",
			ResultView: operator.PrecheckReport,
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage(inputExample),
			ExampleOutput: json.RawMessage(outputExample),
		},
		SetupHint: las.SetupHint,
		VideoDemo: &operator.VideoDemo{
			Title:       "黑屏样片",
			Description: "公开样片展示 10 秒黑屏，实际预检使用输入中的媒体。",
			Before:      "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_precheck/v1/black_screen_10s.mp4",
		},
		ExternalData:   las.ExternalData,
		ExternalAction: "发送并运行",
		TaskExecution: operator.TaskExecution{
			Dependency: operator.Dependency{
				Connection:     operator.LASArkConnection,
				ConfigRevision: las.PolicyRevision,
			},
		},
	}
}
