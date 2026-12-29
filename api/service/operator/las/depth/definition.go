// Package depth 声明视觉深度估计的公开契约与执行依赖。
package depth

import (
	_ "embed"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// ID 是平台与 LAS 共用的算子编号。
const ID = "las_video_depth"

//go:embed examples/input.json
var inputExample string

//go:embed examples/output.json
var outputExample string

// Definition 提供视觉深度估计的接入说明、测试输入和回执示例。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		TaskSummary: operator.TaskSummary{
			ID:          ID,
			Name:        "视觉深度估计",
			Category:    "火山数据湖",
			Icon:        "depth",
			Description: "从单目或双目视频估计逐像素深度，可生成相机内参、视差和深度可视化。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: "单目最长边 ≤2160 像素，最多选 18,000 帧、600 秒。双目每路 ≤8 GiB，帧率、分辨率和时间线须一致。源视频最多 216,000 帧。",
			Parameters: []operator.Parameter{
				{
					Name:        "camera_type",
					Type:        "string",
					Required:    true,
					Description: "monocular（单目）或 stereo（双目）。",
				},
				{
					Name:        "video_url",
					Type:        "string | string[]",
					Required:    true,
					Description: "HTTPS 或 TOS 地址。单目或拼接双目传一个地址，分离双目按左、右顺序传两个地址。",
				},
				{
					Name:        "template",
					Type:        "object",
					Required:    true,
					Description: "单目 id 为 depth 或 depth_intrinsics，paras 可选 relative / metric 和 standard / high。双目用 stereo_standard，拼接时设 paras.input.video_layout.mode 为 packed，原始镜头提供完整标定。",
				},
				{
					Name:        "output_tos_path",
					Type:        "string",
					Description: "可写的 TOS 目录。省略时仅返回临时下载链接。",
				},
			},
		},
		TaskOutput: operator.TaskOutput{
			OutputHint: "artifacts 包含结果清单和深度文件。url 有效期 24 小时，请及时下载；指定 TOS 目录时还返回 tos_url。",
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage(inputExample),
			ExampleOutput: json.RawMessage(outputExample),
		},
		SetupHint:      las.SetupHint,
		ExternalData:   las.ExternalData,
		ExternalAction: "发送并运行",
		TaskExecution: operator.TaskExecution{
			Dependency: operator.Dependency{
				Connection:     operator.LASConnection,
				ConfigRevision: las.PolicyRevision,
			},
		},
	}
}
