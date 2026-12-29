// 本文件按控制台顺序嵌入完整示例，每个模板都声明同一目录下的输入与输出。
package annotationquality

import (
	_ "embed"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

//go:embed examples/action_timeline/input.json
var timelineExampleInput string

//go:embed examples/action_timeline/output.json
var timelineExampleOutput string

//go:embed examples/segment_description/input.json
var segmentExampleInput string

//go:embed examples/segment_description/output.json
var segmentExampleOutput string

//go:embed examples/video_annotation/input.json
var videoExampleInput string

//go:embed examples/video_annotation/output.json
var videoExampleOutput string

//go:embed examples/batch_report/input.json
var batchExampleInput string

//go:embed examples/batch_report/output.json
var batchExampleOutput string

//go:embed examples/hand_pose/input.json
var poseExampleInput string

//go:embed examples/hand_pose/output.json
var poseExampleOutput string

// testExamples 首项同时用于默认接入文档和测试草稿，统计模板不播放样片。
func testExamples() []operator.TestExample {
	return []operator.TestExample{
		{
			Name:      "动作时间线",
			ShowVideo: true,
			ExamplePair: operator.ExamplePair{
				ExampleInput:  json.RawMessage(timelineExampleInput),
				ExampleOutput: json.RawMessage(timelineExampleOutput),
			},
		},
		{
			Name:      "片段描述",
			ShowVideo: true,
			ExamplePair: operator.ExamplePair{
				ExampleInput:  json.RawMessage(segmentExampleInput),
				ExampleOutput: json.RawMessage(segmentExampleOutput),
			},
		},
		{
			Name:      "视频任务核验",
			ShowVideo: true,
			ExamplePair: operator.ExamplePair{
				ExampleInput:  json.RawMessage(videoExampleInput),
				ExampleOutput: json.RawMessage(videoExampleOutput),
			},
		},
		{
			Name: "批次报告",
			ExamplePair: operator.ExamplePair{
				ExampleInput:  json.RawMessage(batchExampleInput),
				ExampleOutput: json.RawMessage(batchExampleOutput),
			},
		},
		{
			Name: "手部轨迹缺帧",
			ExamplePair: operator.ExamplePair{
				ExampleInput:  json.RawMessage(poseExampleInput),
				ExampleOutput: json.RawMessage(poseExampleOutput),
			},
		},
	}
}
