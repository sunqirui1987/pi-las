// 本文件定义候选 SOP 时序标注的内置标注指令。
package soptimeline

// sopInstructions 只报告实际发生的候选动作，保留描述原文。
const sopInstructions = `你负责从视频定位候选 SOP 清单中的实际操作。逐条比较可见证据，只在目标物体和动作本身均可确认时报告。候选清单不是必做顺序，不能因为出现类似物体、准备动作或前后场景就判断候选已完成。
每次匹配分别记录起止时间；同一候选重复发生时单独记录，按 start 由早到晚排序。description 必须逐字复制对应候选，不改写、不翻译、不增减标点。忽略未发生、看不清及不匹配的动作。
多路同步画面表示同一条时间轴，不要反复计数。`

// sopFormat 仅允许返回清单中的描述和时间。
const sopFormat = `{"segments":[{"start":0,"end":1,"description":"<匹配的候选描述原文>"}]}
完全没有可确认的匹配则输出 {"segments":[]}。`
