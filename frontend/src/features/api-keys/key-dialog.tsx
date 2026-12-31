/** 统一采集与训练的资源关联交互，工作台 Key 仅在 API Keys 页面签发。 */
import { useState, useRef } from "react";
import { Modal } from "../../components/modal";
import { Feedback } from "../../components/feedback";
import { KeyPicker } from "./key-picker";

/** 绑定资源和有效的工作台 Key，幂等键只用于当前操作。 */
type BindKey = (id: string, key: string, keyID: string) => Promise<boolean>;

/** 修改资源的 Key 关联，失败后重试同一请求复用原幂等键。 */
export function useKeyBinding(
  id: string,
  bindKey: BindKey,
  refresh: () => void,
) {
  const pending = useRef<{ key: string; id: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  /** 只有保存成功才重新读取关联信息。 */
  async function save(keyID: string) {
    if (busy) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (pending.current?.id !== keyID) {
        pending.current = { key: crypto.randomUUID(), id: keyID };
      }
      await bindKey(id, pending.current.key, keyID);
      refresh();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "保存失败，请重试。");
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, save };
}

/** 成员为录制或发布选择工作台 Key，取消关联不撤销 Key 本身。 */
export function KeyDialog({
  id,
  current,
  bind,
  upload = false,
  close,
  refresh,
}: {
  id: string;
  current?: string;
  upload?: boolean;
  /** 由对应业务适配器提交本资源的关联。 */
  bind: BindKey;
  /** 放弃未保存选择。 */
  close: () => void;
  /** 写入完成后重新获取当前版本。 */
  refresh: () => void;
}) {
  const [selected, select] = useState("");
  const { save, busy, error } = useKeyBinding(id, bind, refresh);
  return (
    <Modal
      title={current ? "更换 API Key" : "关联 API Key"}
      busy={busy}
      onClose={close}
      description={
        upload
          ? "绑定后，仅新的 API Key 可继续上传。已接收的分片和录制到期时间保持不变。"
          : current
            ? "换绑或解除后，使用原 Key 的训练机将无法继续读取此版本。"
            : "允许持有这把 Key 的程序读取此版本。可复用已有 Key，数据版本不变。"
      }
    >
      <div className="modal-form">
        <KeyPicker value={selected} onChange={select} disabled={busy} />
        {error && <Feedback kind="error">{error}</Feedback>}
        <div className="modal-actions">
          {current && !upload && (
            <button disabled={busy} onClick={() => void save("")}>
              解除关联
            </button>
          )}
          <button disabled={busy} onClick={close}>
            取消
          </button>
          <button
            className="primary"
            disabled={busy || !selected || selected === current}
            onClick={() => void save(selected)}
          >
            保存关联
          </button>
        </div>
      </div>
    </Modal>
  );
}
