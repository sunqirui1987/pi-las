/** 工具栏与画布菜单共用的算子和数据集节点选择器。 */
import { useState } from "react";
import { Plus, Search, X } from "lucide-react";
import type { Operator } from "../../adapters/operators/catalog";
import { Feedback } from "../../components/feedback";
import type { NodeCatalog } from "./use-canvas-catalog";

/** 同个算子存在多个兼容输入时，每个端口都是单独选项。 */
export type PaletteOption = { operator: Operator; input?: string };

/** 搜索可添加节点；执行状态只作提示，不阻止编排尚未开放的版本。 */
export function NodePalette({
  catalog,
  candidates,
  editable,
  onAdd,
  onClose,
}: {
  catalog: NodeCatalog;
  candidates?: PaletteOption[];
  editable: boolean;
  onAdd: (operator: Operator, input?: string) => void;
  onClose: () => void;
}) {
  const [search, setSearch] = useState("");
  const query = search.trim().toLowerCase();
  const entries: PaletteOption[] =
    candidates ?? catalog.items.map((operator) => ({ operator }));
  const options = entries.filter(({ operator, input }) => {
    const { name, operator_id: id, category } = operator;
    return [name, id, category, input].some((value) =>
      (value ?? "").toLowerCase().includes(query),
    );
  });
  const title = candidates ? "添加下游节点" : "添加节点";
  const empty = candidates ? "没有兼容的输入端口。" : "没有可添加的节点。";
  const groups = [
    { dataset: true, label: "数据集节点" },
    { dataset: false, label: "算子广场" },
  ];
  return (
    <section
      className="node-palette nodrag nowheel nopan"
      role="dialog"
      aria-label={title}
    >
      <header>
        <strong>{title}</strong>
        <button
          type="button"
          className="canvas-icon"
          aria-label="关闭算子库"
          onClick={onClose}
        >
          <X size={17} aria-hidden />
        </button>
      </header>
      <div className="node-palette-search">
        <Search size={16} aria-hidden />
        <input
          autoFocus
          aria-label="搜索算子"
          placeholder="搜索名称、标识或分类"
          value={search}
          onChange={(event) => setSearch(event.currentTarget.value)}
        />
      </div>
      <div className="node-palette-list">
        {catalog.loading && <Feedback kind="loading">正在读取节点…</Feedback>}
        {catalog.error && (
          <Feedback
            kind="error"
            action={
              <button type="button" onClick={catalog.retry}>
                重试
              </button>
            }
          >
            {catalog.error}
          </Feedback>
        )}
        {!catalog.loading && !catalog.error && options.length === 0 && (
          <p className="muted">{query ? "没有匹配的节点。" : empty}</p>
        )}
        {groups.map(({ dataset, label }) => {
          const entries = options.filter(
            ({ operator }) =>
              (operator.operator_id === "pi.dataset_read") === dataset,
          );
          if (entries.length === 0) {
            return null;
          }
          return (
            <div role="group" aria-label={label} key={label}>
              <p className="node-palette-group-label">{label}</p>
              {entries.map(({ operator: item, input }) => (
                <button
                  type="button"
                  className="node-palette-option"
                  disabled={!editable}
                  key={
                    item.operator_id + "@" + item.version + ":" + (input ?? "")
                  }
                  onClick={() => onAdd(item, input)}
                >
                  <span className="node-palette-name">
                    {item.name}
                    {item.availability !== "AVAILABLE" && (
                      <small>未开放执行</small>
                    )}
                    {input && <small>输入 {input}</small>}
                  </span>
                  <span className="node-palette-category">{item.category}</span>
                  <span className="node-palette-version">{item.version}</span>
                  <Plus size={16} aria-hidden />
                </button>
              ))}
            </div>
          );
        })}
      </div>
    </section>
  );
}
