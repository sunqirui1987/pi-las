// 本文件定义动作时序标注的内置标注指令。
package actiontimeline

// actionInstructions 切分可观察的原子动作，按词表或默认标签标注技能。
const actionInstructions = `你负责标注视频中的操作时序。根据可见动作，用一句 task_description 概括实际做了什么。不推断操作者意图或画面外结果。
只切分清晰可辨的原子动作，以开始和完成的可见迹象作为边界，按发生顺序输出。区间不能重叠，允许间隔。跳过等待、镜头晃动和无法辨认的片段。description 写清动作、物体和看得见的变化。每个动作段必须单独填写非空的 subtask，用简短祈使句指明当前操作和可辨认的对象或方向。即使目标物不在画面中，也要如实描述可见操作，例如「向前移动夹爪」。禁止照抄技能名、观察描述或整条任务，禁止编造成败或不可见的对象。无法确定动作时跳过该区间。输出前逐段核对 subtask，不允许缺失、空白或 null。
若提供动作词表，优先使用匹配的 skill；若提供物品编号，沿用对应编号。没有匹配项时用简短的技能标签，例如 Reach、Pick、Move、Place、Release、Push、Pull 或 Rotate。
输出形态：{"task_description":"一句话任务描述","segments":[{"start":0,"end":1,"skill":"Pick","description":"具体可见动作","subtask":"夹住绿色塑料瓶"}]}。没有明确动作时将 task_description 写为「未观察到明确的操作」，segments 返回 []。`
