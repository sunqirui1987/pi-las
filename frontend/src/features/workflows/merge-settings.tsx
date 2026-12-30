/** 合并和追加复用原有节点面板，只显示本次需要的顺序或主轨选择。 */
import type { Graph } from "../../adapters/workflows/workflows";
import { nodeLabel, moveEarlier } from "./flow-data";

/** 来源顺序来自已保存的入边。主时间线仅在有冲突或曾经选择过时展示。 */
export function MergeSettings({
  graph,
  node,
  editable,
  counts,
  inputNotes,
  conflict,
  onChange,
}: {
  graph: Graph;
  node: string;
  editable: boolean;
  counts?: Record<string, number>;
  inputNotes: Record<string, string>;
  conflict: boolean;
  /** 以一条可撤销的画布变更写入配置。 */
  onChange: (graph: Graph) => void;
}) {
  const selected = graph.nodes.find((item) => item.id === node);
  const primary =
    selected?.primary ?? (node === "output" ? graph.primary : undefined);
  const append = selected?.kind === "append";
  const incoming = graph.edges.filter((edge) => edge.to === node);
  const showPrimary = Boolean(primary || conflict);
  if (node === "output" && !showPrimary) {
    return null;
  }
  /** 只变更汇合位置的主轨选择，不自动更改下游字段绑定。 */
  function setPrimary(value: string) {
    const primary = value || undefined;
    if (node === "output") {
      onChange({ ...graph, primary });
      return;
    }
    onChange({
      ...graph,
      nodes: graph.nodes.map((item) =>
        item.id === node ? { ...item, primary } : item,
      ),
    });
  }
  /** 节点名称后补充本次数据集名，区分多路输入。 */
  function label(id: string) {
    const name = nodeLabel(graph, id);
    return inputNotes[id] ? name + " · " + inputNotes[id] : name;
  }
  return (
    <div className="studio-dataset-form">
      {node !== "output" && (
        <p>
          {append
            ? "按以下顺序追加录制。重复录制会在运行前提示。"
            : "按同一条录制汇集标注，保留各路结果。"}
          {incoming.length < 2 && " 请接入至少两路数据。"}
        </p>
      )}
      {incoming.map(({ from }, i) => (
        <div key={from}>
          {i + 1}. {label(from)}{" "}
          {counts?.[from] !== undefined && <small> · {counts[from]} 条</small>}
          {append && i > 0 && (
            <button
              type="button"
              disabled={!editable}
              onClick={() => onChange(moveEarlier(graph, node, i))}
            >
              上移
            </button>
          )}
        </div>
      ))}
      {showPrimary && (
        <label>
          主动作时间线
          <select
            disabled={!editable}
            value={primary ?? ""}
            onChange={(e) => setPrimary(e.target.value)}
          >
            <option value="">请选择来源</option>
            {incoming.map((edge) => (
              <option key={edge.from} value={edge.from}>
                {label(edge.from)}
              </option>
            ))}
          </select>
        </label>
      )}
    </div>
  );
}
