// Package privacy 声明隐私信息打码的公开契约与执行依赖。
package privacy

import (
	_ "embed"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// ID 是平台与 LAS 共用的算子编号。
const ID = "las_privacy_blur"

//go:embed examples/input.json
var inputExample string

//go:embed examples/output.json
var outputExample string

// Definition 提供隐私信息打码的接入说明、测试输入和回执示例。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		TaskSummary: operator.TaskSummary{
			ID:          ID,
			Name:        "隐私信息打码",
			Category:    "火山数据湖",
			Icon:        "privacy",
			Description: "识别视频中的纸质文档、快递面单、屏幕、卡证、二维码和条形码、车牌。可生成打码视频，也可只检测。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: "已预填处理前的 card.MOV。请把 output_tos_path 换成已授权读写的火山 TOS 目录。",
			Parameters: []operator.Parameter{
				{
					Name:        "url",
					Type:        "string",
					Required:    true,
					Description: "单个可读取的视频地址。支持公网 HTTP、HTTPS（含七牛云下载直链）或 tos:// 地址。",
				},
				{
					Name:        "categories",
					Type:        "string[]",
					Description: "省略时处理全部六类。指定时只处理所选项，至少一项且不能重复。document（纸质文档）、shipping_label（快递面单）、screen（屏幕）、card（卡证）、code（二维码和条形码）、license_plate（车牌）。",
				},
				{
					Name:        "output_tos_path",
					Type:        "string",
					Required:    true,
					Format:      operator.TOSDirectory,
					Description: "填写 tos://bucket/path 目录前缀，不能带查询参数或片段。LAS 自动创建任务子目录，无需文件名。",
				},
				{
					Name:        "render",
					Type:        "boolean",
					Description: "默认 true。设为 false 时仅生成 result.json，Poll 返回的媒体地址为 null。",
				},
				{
					Name:        "blur_sigma_ratio",
					Type:        "number",
					Description: "范围 (0, 0.25]，默认 0.04。高斯模糊的 sigma 等于画面短边像素数乘以该值。增大只会加强模糊，不扩大掩码。render 为 false 时不用于渲染。",
				},
			},
		},
		TaskOutput: operator.TaskOutput{
			OutputHint: "完成后，result_json 指向任务子目录内的检测结果文件，output_tos_path 指向打码 MP4。仅检测时媒体地址为 null。请通过有读取权限的 TOS 客户端获取文件。",
			ResultView: operator.PrivacyReport,
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage(inputExample),
			ExampleOutput: json.RawMessage(outputExample),
		},
		SetupHint: las.SetupHint,
		Limits: []operator.UsageLimit{
			{
				Label:       "单次输入",
				Description: "一个可完整解码的视频文件，仅含一路视频流。",
			},
			{
				Label:       "输入地址",
				Description: "LAS 可读取的 HTTP、HTTPS 或 TOS 地址。七牛云 Kodo 视频请使用下载直链，私有链接须在排队和处理期间保持有效。",
			},
			{
				Label:       "视频格式",
				Description: "推荐 MP4、MOV 或 MKV 容器，H.264 或 H.265 编码。",
			},
			{
				Label:       "文件大小",
				Description: "不超过 5 GiB（5,368,709,120 字节）。",
			},
			{
				Label:       "视频时长",
				Description: "不超过 30 分钟（1,800 秒）。",
			},
			{
				Label:       "单帧像素数",
				Description: "宽 × 高不超过 2,073,600 像素，1920 × 1080 正好达到上限。",
			},
			{
				Label:       "输出存储",
				Description: "必须指定 LAS 可读写的火山 TOS 目录（tos://bucket/path）。七牛云地址不能作为输出目录。",
			},
			{
				Label:       "输出格式",
				Description: "默认生成 MP4 打码视频和 result.json。render 为 false 时只生成 JSON。",
			},
		},
		VideoDemo: &operator.VideoDemo{
			Title:       "公开样片对照",
			Description: "播放或拖动任一视频，同步查看卡证区域。",
			Before:      "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_privacy_blur/card.MOV",
			After:       "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_privacy_blur/card_blurred.mp4",
		},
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
