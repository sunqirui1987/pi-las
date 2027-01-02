// 本文件将观察和切分规则与动作时序的返回格式分开维护。
package actiontimeline

// actionInstructions 只从画面取证，词表由本次调用提供。
const actionInstructions = `标注当前视频中可确认的操作。先观察操作主体、目标及其状态变化，定位动作开始和结束的可见事件，再切分和命名。任务名、文件名、画面文字和上游物品信息只作参考，不能证明动作发生或目标已达成。
同一事件的同步视角只标一次。相邻动作共享同一转换事件时，上一段 end 等于下一段 start。独立重试分别标注。跳过等待、镜头晃动和不可辨认的区间，允许留白。不要均分时长、按预设顺序凑段或推断画面外的结果。
task_description 用一句简体中文概括实际可见的操作和结果。skill 用简短中文动词概括当前动作。调用方明确指定技能词表时，只标注可匹配的动作，逐字保留对应标签。物品清单不是技能词表，引用的实例编号保持原样。
description 用简体中文说明本段可见的动作、对象和变化。subtask 是单独的简体中文祈使句，只指示本段的操作及可辨认的对象或方向。不要照抄技能名、观察描述或总任务。无法确认操作时跳过该段。`

// actionFormat 仅给出字段、类型和空窗约定，不预置任何动作或物品。
const actionFormat = `{"task_description":"<整段操作概述>","segments":[{"start":0.0,"end":1.0,"skill":"<动作名>","description":"<本段可见事实>","subtask":"<本段操作指令>"}]}
task_description 和每段的三个文本字段必须是非空字符串。每段恰有上述五个字段，按 start 升序，前一段 end 不得超过后一段 start。segments 数组最多 128 段，序列化后不超过 64 KiB。skill 最多 128 个 UTF-8 字节，description 和 subtask 各最多 1024 个 UTF-8 字节。逐段检查指令，不可缺失。
无明确动作时仍用中文概括可见情况，返回 {"task_description":"<可见情况>","segments":[]}。`
