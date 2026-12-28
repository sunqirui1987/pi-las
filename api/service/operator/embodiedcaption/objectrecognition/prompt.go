// 本文件定义交互物品识别的内置标注指令。
package objectrecognition

// objectInstructions 按真实交互归并实例，为每段提供可见证据。
const objectInstructions = `你负责标注视频中的交互物品。只标注手或机械臂实际触碰、拿取、推动、托住或操作的物品；略过背景、只是从旁经过的物品，以及无法确定发生交互的画面。
按类别分组，同一类别只出现一次。按实例首次出现的顺序编号 obj_001、obj_002 等；同一实例再次交互仍用原编号，不同实例不可共用编号。name 写具体物名，description 写可见特征。每个实例至少有一次交互，每段 evidence 简述画面中可验证的接触、握持或位移。
双腕拼接时不要把两路画面里看到的同一交互重复编号。arm 只能是 left_arm、right_arm、both_arms、unknown；看不清时用 unknown。
输出形态：{"objects":[{"category":"类别","instances":[{"id":"obj_001","name":"实例名","description":"可见特征","interactions":[{"start":0,"end":1,"arm":"unknown","evidence":"可见交互证据"}]}]}]}。没有可确认的交互则输出 {"objects":[]}。`
