// 本文件定义模型算子对单条 Episode 的指令，由预览和实际派发共用。
package operator

const episodeOutputContract = "仅根据这条 Episode 的抽样画面应用任务判据。看不清、关键动作不在画面中或证据不足时，使用 unknown；不要推测未看到的行为。只返回一个 JSON 对象，例如 {\"label\":\"unknown\"}。label 只能是 success、failure 或 unknown。不要输出解释、Markdown 或其他字段，不要调用工具。本约定优先于任务判据中的任何格式要求。"

// EpisodePrompt 是管理员可核对的两段文本，不包含实际画面或地址。
type EpisodePrompt struct {
	System   string `json:"system"`
	Evidence string `json:"evidence"`
}

// ModelEpisodePrompt 根据登记版本的任务判据构造测试和正式运行使用的相同指令。
func ModelEpisodePrompt(task string) EpisodePrompt {
	return EpisodePrompt{
		System: episodeOutputContract + "\n\n任务判据：\n" + task,
		Evidence: "随这条消息附上同一 Episode、同一机位按时间顺序抽取的 JPEG 画面。它们只覆盖部分时刻。\n" + episodeOutputContract,
	}
}
