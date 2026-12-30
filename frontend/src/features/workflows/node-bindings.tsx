/** 展示每步可绑定的目标及已选来源，实例状态由画布维护。 */
import { useState } from "react";
import type {
  FieldContract,
  FlowNode,
  InputBinding,
  NodeSpec,
  StepBinding,
  SchemaField,
} from "../../adapters/workflows/workflows";
import { activeTemplate, type Choice } from "./use-binding-choices";

/** 来源的身份由引用决定，固定值与标注的子路径通过另外的控件编辑。 */
function sameChoice(b: InputBinding, c: Choice["binding"]) {
  if (b.source !== c.source) {
    return false;
  }
  if (b.source === "literal" || b.source === "episode") {
    return true;
  }
  if (b.source === "annotation") {
    return b.annotation_id === c.annotation_id;
  }
  return (
    b.node_id === c.node_id &&
    b.output === c.output &&
    (b.path ?? "") === (c.path ?? "")
  );
}

/** 结构化固定值保留编辑草稿，语法错误时传入不可作为对象或数组运行的文本。 */
function StructuredValue({
  value,
  disabled,
  onChange,
  onFinish,
}: {
  value: unknown;
  disabled: boolean;
  /** 只在输入合法时保留原生 JSON 类型。 */
  onChange: (value: unknown) => void;
  /** 失焦时结束编辑合并。 */
  onFinish: () => void;
}) {
  const [draft, setDraft] = useState<string>();
  const [invalid, setInvalid] = useState(false);
  return (
    <label>
      固定 JSON
      <textarea
        disabled={disabled}
        maxLength={16000}
        value={
          draft ??
          (typeof value === "string" ? value : JSON.stringify(value, null, 2))
        }
        onBlur={() => {
          setDraft(undefined);
          onFinish();
        }}
        onChange={(event) => {
          const text = event.target.value;
          setDraft(text);
          try {
            const parsed: unknown = JSON.parse(text);
            setInvalid(false);
            onChange(parsed);
          } catch {
            setInvalid(true);
            onChange(text);
          }
        }}
      />
      {invalid && <small role="alert">JSON 尚未填写完整，运行前请修正。</small>}
    </label>
  );
}

/** 用字段声明和业务类型提供可选来源，原选择失效时保留可定位提示。 */
function BindingField({
  field,
  selected,
  choices,
  cameras,
  disabled,
  change,
  finish,
}: {
  field: SchemaField;
  selected?: InputBinding;
  choices: Choice[];
  cameras: string[];
  disabled: boolean;
  /** 更新当前目标，清空后恢复模板默认。 */
  change: (value?: InputBinding) => void;
  /** 提交连续编辑的最后一次修改。 */
  finish: () => void;
}) {
  const target = field.path;
  const label = field.label + (field.required ? " *" : "");
  if (field.type === "video") {
    return (
      <label>
        {label}

        <select
          disabled={disabled}
          value={selected?.camera ?? ""}
          onChange={(event) =>
            change(
              event.target.value
                ? { target, source: "camera", camera: event.target.value }
                : undefined,
            )
          }
        >
          <option value="">自动选择首个机位</option>
          {selected?.camera && !cameras.includes(selected.camera) && (
            <option value={selected.camera}>待核对 · {selected.camera}</option>
          )}
          {cameras.map((camera) => (
            <option key={camera} value={camera}>
              {camera}
            </option>
          ))}
        </select>
      </label>
    );
  }
  const options: Choice[] = [
    {
      label: "固定值",
      binding: {
        source: "literal",
        value: field.default ?? field.enum?.[0] ?? "",
      },
    },
    ...(selected?.source === "episode"
      ? [
          {
            label: "录制信息",
            binding: { source: "episode" as const, path: selected.path },
          },
        ]
      : []),
    ...choices.filter(({ field: output }) => {
      if (!output) {
        return true;
      }
      if (field.accepts && output.semantic === field.accepts) {
        return true;
      }
      if (
        output.type !== field.type &&
        !(output.type === "integer" && field.type === "number")
      ) {
        return false;
      }
      if (field.item && output.item && field.item !== output.item) {
        return false;
      }
      return (
        !field.semantic ||
        field.type === "string" ||
        output.semantic === field.semantic
      );
    }),
  ];
  const current = selected
    ? options.findIndex((item) => sameChoice(selected, item.binding))
    : -1;
  const unavailable = !!selected && current === -1;
  let fallback = "未填写";
  if (field.source === "default_model") {
    fallback = "平台默认模型";
  }
  if (field.source === "episode") {
    fallback = field.select === "/tasks" ? "使用录制任务列表" : "使用录制信息";
  }
  if (field.default !== undefined) {
    fallback = "默认 · " + String(field.default);
  }
  /** 保存固定值时不携带上一个来源的引用。 */
  function literal(value: unknown) {
    change({ target, source: "literal", value });
  }
  // 没有其他可用来源时，直接编辑文本，清空后恢复算子声明的默认值。
  const simpleText =
    field.type === "string" &&
    !field.enum &&
    !field.per_episode &&
    (!selected || selected.source === "literal") &&
    options.length === 1;
  if (simpleText) {
    const input = {
      "aria-label": field.label,
      disabled,
      maxLength: field.max ?? 16000,
      value: String(selected?.value ?? ""),
      placeholder:
        field.source === "default_model"
          ? "使用平台默认模型"
          : String(
              field.default ??
                (field.required ? "请输入" + field.label : "选填"),
            ),
      onBlur: finish,
      /** 删除手填文本时撤销覆盖，避免提交空模型名。 */
      onChange: (
        event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>,
      ) => {
        if (event.target.value === "") {
          change();
          return;
        }
        literal(event.target.value);
      },
    };
    return (
      <label>
        {label}
        {field.source === "default_model" ? (
          <input {...input} />
        ) : (
          <textarea {...input} rows={2} />
        )}
      </label>
    );
  }
  return (
    <div className="studio-binding-field">
      <label>
        {label}
        <select
          aria-label={field.label + "来源"}
          disabled={disabled}
          value={unavailable ? "missing" : String(current)}
          onChange={(event) => {
            const option = options[Number(event.target.value)];
            change(option ? { target, ...option.binding } : undefined);
          }}
        >
          <option value="-1">{fallback}</option>
          {unavailable && (
            <option value="missing" disabled>
              来源已失效 · {selected.output ?? selected.annotation_id}
            </option>
          )}
          {options.map((choice, i) => (
            <option key={i} value={i}>
              {choice.label}
            </option>
          ))}
        </select>
      </label>
      {selected &&
        (selected.source === "annotation" || selected.source === "episode") && (
          <label>
            字段路径
            <input
              disabled={disabled}
              placeholder="留空读取整值"
              maxLength={512}
              value={selected.path ?? ""}
              onBlur={finish}
              onChange={(event) =>
                change({ ...selected, path: event.target.value })
              }
            />
          </label>
        )}
      {selected?.source === "literal" && field.enum && (
        <label>
          {field.label}取值
          <select
            disabled={disabled}
            value={String(selected.value)}
            onChange={(event) => literal(event.target.value)}
          >
            {field.enum.map((value) => (
              <option key={value} value={value}>
                {value}
              </option>
            ))}
          </select>
        </label>
      )}
      {selected?.source === "literal" &&
        !field.enum &&
        field.type === "string" && (
          <label>
            {field.label}取值
            <textarea
              disabled={disabled}
              maxLength={field.max ?? 16000}
              value={String(selected.value ?? "")}
              onBlur={finish}
              onChange={(event) => literal(event.target.value)}
            />
          </label>
        )}
      {selected?.source === "literal" && field.item === "string" && (
        <label>
          每行一项
          <textarea
            disabled={disabled}
            maxLength={16000}
            value={
              Array.isArray(selected.value) ? selected.value.join("\n") : ""
            }
            onChange={(event) => literal(event.target.value.split("\n"))}
            onBlur={finish}
          />
        </label>
      )}
      {selected?.source === "literal" &&
        field.type !== "string" &&
        field.item !== "string" && (
          <StructuredValue
            value={selected.value}
            onChange={literal}
            onFinish={finish}
            disabled={disabled}
          />
        )}
    </div>
  );
}

/** 每张卡片编辑一个算子，切换模板后只保存新模板的选择。 */
export function NodeBindings({
  node,
  spec,
  contracts,
  choices,
  cameras,
  editable,
  onBinding,
  onFinish,
}: {
  node: FlowNode;
  spec: NodeSpec;
  contracts: FieldContract[];
  choices: Choice[];
  cameras: string[];
  editable: boolean;
  /** 按步骤替换当前模板和已选字段。 */
  onBinding: (step: StepBinding, target?: string) => void;
  /** 结束一次字段编辑。 */
  onFinish: () => void;
}) {
  const [step] = spec.steps;
  const [contract] = contracts;
  const selected = node.steps?.find((entry) => entry.key === step.key);
  const template = activeTemplate(contract.templates, selected);
  return (
    <div className="studio-dataset-form" aria-label="步骤输入绑定">
      <div className="studio-binding">
        {contract.templates.length > 1 && (
          <label>
            执行模板
            <select
              disabled={!editable}
              value={template?.id ?? ""}
              onChange={(event) =>
                onBinding({
                  key: step.key,
                  template: event.target.value,
                  bindings: [],
                })
              }
            >
              <option value="" disabled>
                请选择模板
              </option>
              {contract.templates.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name}
                </option>
              ))}
            </select>
          </label>
        )}
        {template?.inputs
          .filter((field) => field.source !== "constant")
          .map((field) => (
            <BindingField
              key={template.id + field.path}
              field={field}
              choices={choices}
              cameras={cameras}
              disabled={!editable}
              selected={selected?.bindings?.find(
                (b) => b.target === field.path,
              )}
              finish={onFinish}
              change={(value) => {
                const bindings = (selected?.bindings ?? []).filter(
                  (b) => b.target !== field.path,
                );
                if (value) {
                  bindings.push(value);
                }
                onBinding(
                  { key: step.key, template: template.id, bindings },
                  value?.source === "literal" ? field.path : undefined,
                );
              }}
            />
          ))}
        {contract.action_segments && (
          <small className="muted">动作分段同步到结果时间轴。</small>
        )}
      </div>
    </div>
  );
}
