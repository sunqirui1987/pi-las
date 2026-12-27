/** 将公开参数声明映射到节点编辑控件，不解析任何远程 Schema。 */
import { useState } from "react";
import { Maximize2 } from "lucide-react";
import { PromptEditor } from "./prompt-editor";
import type { ParameterSpec } from "../../adapters/operators/catalog";

/** 判断是否应把字符串作为多行提示词编辑。 */
export function isPrompt(spec: ParameterSpec) {
  return spec.type === "string" && spec["x-ui"] === "prompt";
}

/** 使用选项索引保留枚举的 JSON 类型，清空覆盖值后交由算子处理缺省值。 */
export function OperatorParameter({
  name,
  spec,
  value,
  required,
  expandable = false,
  onChange,
}: {
  name: string;
  spec: ParameterSpec;
  value: unknown;
  required: boolean;
  expandable?: boolean;
  onChange: (value: unknown) => void;
}) {
  const [expanded, setExpanded] = useState(false);
  const scalar =
    typeof value === "string" || typeof value === "number" ? value : "";
  const caption = spec.title || (isPrompt(spec) ? "提示词" : name);
  const limit = spec.maxLength;
  const prompt = isPrompt(spec);
  const options =
    spec.enum ?? (spec.type === "boolean" ? [true, false] : undefined);
  const choice = options?.findIndex((option) => Object.is(option, value)) ?? -1;
  const placeholder = spec.default === undefined ? "" : String(spec.default);
  const numeric = spec.type === "integer" || spec.type === "number";
  if (!options && !numeric && spec.type !== "string") return null;

  if (prompt && !options) {
    const initial = typeof scalar === "string" ? scalar : "";
    const hint = placeholder || "输入要交给模型的提示词…";
    return (
      <div className="prompt-field">
        {expandable && (
          <button
            className="canvas-icon prompt-expand"
            type="button"
            aria-label={"展开" + caption}
            title={"展开" + caption}
            onClick={() => setExpanded(true)}
          >
            <Maximize2 size={15} aria-hidden />
          </button>
        )}
        <label>
          <span>
            {caption}
            {required && <span aria-hidden="true"> *</span>}
          </span>
          <textarea
            aria-required={required}
            value={initial}
            rows={5}
            minLength={spec.minLength}
            maxLength={limit}
            placeholder={hint}
            onChange={(event) =>
              onChange(event.currentTarget.value || undefined)
            }
          />
          {spec.description && (
            <small className="muted">{spec.description}</small>
          )}
        </label>
        {expanded && (
          <PromptEditor
            title={caption}
            initial={initial}
            placeholder={hint}
            limit={limit}
            onClose={() => setExpanded(false)}
            onApply={(value) => {
              if (value !== initial) onChange(value || undefined);
              setExpanded(false);
            }}
          />
        )}
      </div>
    );
  }
  return (
    <label>
      <span>
        {caption}
        {required && <span aria-hidden="true"> *</span>}
      </span>
      {options ? (
        <select
          aria-required={required}
          value={choice < 0 ? "" : String(choice)}
          onChange={(event) => {
            const selected = event.currentTarget.value;
            onChange(selected === "" ? undefined : options[Number(selected)]);
          }}
        >
          <option value="">
            {placeholder ? "默认：" + placeholder : "请选择"}
          </option>
          {options.map((option, index) => (
            <option key={index} value={index}>
              {typeof option === "boolean"
                ? option
                  ? "开启"
                  : "关闭"
                : String(option)}
            </option>
          ))}
        </select>
      ) : numeric ? (
        <input
          aria-required={required}
          type="number"
          step={spec.type === "integer" ? 1 : "any"}
          min={spec.minimum}
          max={spec.maximum}
          placeholder={placeholder}
          value={scalar}
          onChange={(event) => {
            if (event.currentTarget.validity.badInput) return;
            const number = event.currentTarget.valueAsNumber;
            onChange(Number.isFinite(number) ? number : undefined);
          }}
        />
      ) : (
        <input
          aria-required={required}
          type="text"
          minLength={spec.minLength}
          maxLength={limit}
          value={scalar}
          placeholder={placeholder}
          onChange={(event) => onChange(event.currentTarget.value || undefined)}
        />
      )}
      {spec.description && <small className="muted">{spec.description}</small>}
    </label>
  );
}
