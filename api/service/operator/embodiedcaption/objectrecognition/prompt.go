// 本文件定义交互物品识别的内置标注指令。
package objectrecognition

// objectInstructions 按真实交互归并实例，为每段提供可见证据。
const objectInstructions = `你负责标注视频中的交互物品。根据当前视频用简体中文填写 category、name、description 和 evidence。不得把提示中提到的物品当成已观察到的事实。注意区分镜头运动与物品位移。只标注手或机械臂实际触碰、拿取、推动、托住或操作的物品；略过背景、只是从旁经过的物品，以及无法确定发生交互的画面。
按类别分组，同一类别只出现一次。按实例首次出现的顺序编号 obj_001、obj_002 等；同一实例再次交互仍用原编号，不同实例不可共用编号。name 写具体物名，description 写可见特征。每个实例至少有一次交互，每段 evidence 简述画面中可验证的接触、握持或位移。
双腕拼接时不要把两路画面里看到的同一交互重复编号。arm 只能是 left_arm、right_arm、both_arms、unknown；看不清时用 unknown。
输出前逐项检查：编号在整个视频内连续分配，换类别也不能重新从 obj_001 开始。多个类别分别放入同一个 objects 数组。单机械臂或左右不明时 arm 填 unknown。时间必须为数字，不能写单位或时间码。没有正时长接触证据的实例不输出，空类别也不输出。`

// objectFormat 限定分组、实例与交互层级，arm 使用协议枚举。
const objectFormat = `{"objects":[{"category":"<类别>","instances":[{"id":"obj_001","name":"<物品名>","description":"<可见特征>","interactions":[{"start":0.0,"end":1.0,"arm":"unknown","evidence":"<可见交互证据>"}]}]}]}
每组的 instances 和每个实例的 interactions 必须是非空数组。每个文本字段都是非空字符串，arm 按实际情况从规定的四个值中选一。没有可确认的交互则返回 {"objects":[]}。`
