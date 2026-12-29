/** 接入文档和在线测试共用后端发布的模板名称与顺序。 */
import type { TestExample } from "../../adapters/operators/catalog";

/** 只负责发出选择意图，草稿和已提交回执由测试区单独维护。 */
export function OperatorExampleSelect({
  examples,
  value,
  disabled,
  previous,
  onSelect,
}: {
  examples?: TestExample[];
  value: number;
  disabled?: boolean;
  previous?: boolean;
  /** 切换到指定示例，-1 代表上次保留的输入。 */
  onSelect: (index: number) => void;
}) {
  if (!examples?.length) {
    return null;
  }
  return (
    <label className="operator-test-field">
      选择示例
      <select
        value={value}
        disabled={disabled}
        onChange={(event) => onSelect(Number(event.target.value))}
      >
        {previous && <option value={-1}>上次输入</option>}
        {examples.map((example, index) => (
          <option key={example.name} value={index}>
            {example.name}
          </option>
        ))}
      </select>
    </label>
  );
}
