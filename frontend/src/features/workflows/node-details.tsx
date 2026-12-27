/** 节点编辑卡展示公开配置和上游引用；执行调用不经过这张卡。 */
import { Link2, X } from "lucide-react";
import type { Operator } from "../../adapters/operators/catalog";
import type { GraphNode } from "../../adapters/workflows/drafts";
import { isPrompt, OperatorParameter } from "../operators/operator-parameter";

/** 展示所选版本声明的参数，提示词优先，未接输入保留可见。 */
export function NodeDetails({
  node,
  operator,
  references,
  onEdit,
  onRemove,
  onClose,
}: {
  node: GraphNode;
  operator: Operator;
  references: string[];
  onEdit: (name: string, value: unknown) => void;
  onRemove: () => void;
  onClose: () => void;
}) {
  const properties = Object.entries(
    operator.parameters_schema.properties ?? {},
  );
  const prompts = properties.filter(([, spec]) => isPrompt(spec));
  const settings = properties.filter(([, spec]) => !isPrompt(spec));
  const required = operator.parameters_schema.required ?? [];
  return (
    <section className="node-editor" aria-label="节点属性">
      <header className="node-editor-header">
        <div>
          <strong>{operator.name}</strong>
          <small className="muted">{operator.description}</small>
        </div>
        <button
          type="button"
          className="canvas-icon"
          aria-label="关闭节点属性"
          onClick={onClose}
        >
          <X size={16} aria-hidden />
        </button>
      </header>
      {prompts.map(([name, spec]) => (
        <OperatorParameter
          expandable
          key={name}
          name={name}
          spec={spec}
          value={node.parameters?.[name]}
          required={required.includes(name)}
          onChange={(value) => onEdit(name, value)}
        />
      ))}
      {settings.length > 0 && (
        <div className="node-editor-settings">
          {settings.map(([name, spec]) => (
            <OperatorParameter
              key={name}
              name={name}
              spec={spec}
              value={node.parameters?.[name]}
              required={required.includes(name)}
              onChange={(value) => onEdit(name, value)}
            />
          ))}
        </div>
      )}
      <div className="node-editor-references" aria-label="上游引用">
        <Link2 size={15} aria-hidden />
        <span>
          {references.length ? references.join("、") : "没有上游引用"}
        </span>
      </div>
      <footer className="node-editor-footer">
        <small className="muted">版本 {node.version}</small>
        <button type="button" className="danger" onClick={onRemove}>
          删除节点
        </button>
      </footer>
    </section>
  );
}
