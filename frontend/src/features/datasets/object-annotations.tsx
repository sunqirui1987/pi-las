/** 物品识别结果按类别和实例呈现，支持按交互时间定位。 */
import { clock } from "./episode-time";

/** 每段接触以当前 Episode 的相对秒数定位。 */
type Interaction = {
  arm: string;
  start: number;
  end: number;
  evidence: string;
};

/** 实例保留唯一编号，交互可为空。 */
type Instance = {
  name: string;
  description: string;
  interactions: Interaction[];
};

/** 识别结果允许同类物品出现多个实例。 */
type ObjectOutput = { objects: { category: string; instances: Instance[] }[] };

/** 按实际输出验证嵌套字段，陌生结构交给原文入口。 */
export function objectValue(text: string): ObjectOutput | undefined {
  let result;
  try {
    result = JSON.parse(text);
  } catch {
    return undefined;
  }
  if (!Array.isArray(result?.objects)) {
    return undefined;
  }
  for (const group of result.objects) {
    if (
      typeof group?.category !== "string" ||
      !Array.isArray(group.instances)
    ) {
      return undefined;
    }
    for (const item of group.instances) {
      if (
        typeof item?.name !== "string" ||
        typeof item.description !== "string" ||
        !Array.isArray(item.interactions)
      ) {
        return undefined;
      }
      for (const event of item.interactions) {
        if (
          typeof event?.arm !== "string" ||
          typeof event.evidence !== "string" ||
          !Number.isFinite(event.start) ||
          !Number.isFinite(event.end)
        ) {
          return undefined;
        }
      }
    }
  }
  return result;
}

/** 未知机械臂标识按原值显示。 */
function armName(arm: string) {
  if (arm === "right_arm") {
    return "右臂";
  }
  if (arm === "left_arm") {
    return "左臂";
  }
  return arm;
}

/** 将物品描述与交互证据放在同一段，点击时间返回播放器。 */
export function ObjectAnnotations({
  value,
  seek,
}: {
  value: ObjectOutput;
  seek: (seconds: number) => void;
}) {
  if (!value.objects.length) return <p className="muted">未识别到物品。</p>;
  return value.objects.map((group, g) => (
    <div className="annotation-group" key={g}>
      {group.instances.map((item, i) => (
        <div className="annotation-item" key={i}>
          <strong>
            {item.name} <small className="muted">{group.category}</small>
          </strong>
          <p>{item.description}</p>
          {item.interactions.map((event, j) => (
            <div className="annotation-contact" key={j}>
              <button
                type="button"
                className="annotation-time"
                onClick={() => seek(event.start)}
              >
                {clock(event.start, true)} – {clock(event.end, true)}
              </button>
              <span>{armName(event.arm)}</span>
              <p>{event.evidence}</p>
            </div>
          ))}
        </div>
      ))}
    </div>
  ));
}
