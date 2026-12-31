/** 采集与训练共用的工作台 Key 选择器，只使用公开编号和名称。 */
import { listTokens } from "../../adapters/tokens/tokens";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";

/** 允许在新标签创建 Key 后刷新列表，不在业务表单接收明文。 */
export function KeyPicker({
  value,
  disabled,
  onChange,
}: {
  value: string;
  disabled: boolean;
  /** 仅向关联表单传递 Key 编号。 */
  onChange: (id: string) => void;
}) {
  const keys = useResource(listTokens);
  const available = keys.value?.some((item) => item.id === value);
  return (
    <div className="key-picker">
      <label>
        工作台 API Key
        <select
          required
          disabled={disabled || !keys.value?.length}
          value={available ? value : ""}
          onChange={(event) => onChange(event.target.value)}
        >
          <option value="" disabled>
            {keys.value?.length === 0 ? "请先创建 API Key" : "选择已有 API Key"}
          </option>
          {keys.value?.map((item) => (
            <option key={item.id} value={item.id}>
              {item.name} · {item.id.slice(-8)}
            </option>
          ))}
        </select>
      </label>
      <ResourceFeedback {...keys} />
      <div>
        <a href="/api-keys" target="_blank" rel="noopener noreferrer">
          管理 API Keys ↗
        </a>
        <button
          type="button"
          disabled={disabled || keys.loading}
          onClick={() => {
            onChange("");
            keys.retry();
          }}
        >
          刷新列表
        </button>
      </div>
    </div>
  );
}
