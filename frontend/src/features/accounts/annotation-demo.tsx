"use client";

/** 公开的动作标注示意使用本地渲染的关键帧，不读取工作台数据或发起执行。 */
import Image from "next/image";
import { useState } from "react";

const stages = [
  { pose: "reach", name: "接近", description: "夹爪张开，靠近方块" },
  { pose: "grip", name: "夹取", description: "夹爪闭合，提起方块" },
  { pose: "place", name: "放置", description: "夹爪松开，放下方块" },
];

/** 选择动作片段，同步更新关键帧、物品标记和动作说明。 */
export function AnnotationDemo() {
  const [selected, setSelected] = useState(1);
  const stage = stages[selected];
  return (
    <figure className="annotation-demo" aria-label="机械臂动作标注示例">
      <div className="demo-image" data-pose={stage.pose}>
        <div className="demo-floor" aria-hidden />
        <Image
          src={"/robot-" + stage.pose + ".webp"}
          alt={stage.description}
          width={1584}
          height={1275}
          unoptimized
        />
        <div className="demo-target" aria-hidden>
          <span>方块</span>
        </div>
      </div>
      <figcaption>
        <span className="demo-label">标注示例</span>
        <div role="group" aria-label="切换动作片段">
          {stages.map(({ pose, name, description }, index) => (
            <button
              key={pose}
              type="button"
              aria-pressed={selected === index}
              title={description}
              onClick={() => setSelected(index)}
            >
              <span>0{index + 1}</span> {name}
            </button>
          ))}
        </div>
      </figcaption>
    </figure>
  );
}
