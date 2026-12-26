/** 登记普通 API 算子或使用AI智能体连接的大模型算子。 */
"use client";

import Link from "next/link";
import { useState, type FormEvent } from "react";
import { listManagedModels } from "../../adapters/admin/operators";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { useOperatorRegistration } from "./use-operator-registration";

/** 只在大模型表单读取目录，不自动替用户选择模型。 */
function ManagedModelSelect() {
  const models = useResource(listManagedModels);
  return (
    <div className="operator-form-wide">
      <label>
        模型 ID
        <select
          name="model_id"
          required
          defaultValue=""
          aria-describedby="managed-model-requirement"
        >
          <option value="" disabled>
            选择 Modelink 模型
          </option>
          {models.value?.map((id) => (
            <option key={id} value={id}>
              {id}
            </option>
          ))}
        </select>
      </label>
      <p id="managed-model-requirement" className="operator-form-hint">
        请选择支持 JPEG 图像输入的模型。数据集由平台处理，模型只接收抽样画面。
      </p>
      <ResourceFeedback {...models} />
      {models.value?.length === 0 && <p>Modelink 暂无可选模型。</p>}
    </div>
  );
}

/** 测试和登记分别触发；已登记的版本不会因测试而改变。 */
export function OperatorRegistration({
  onClose,
  onSaved,
}: {
  onClose: () => void;
  onSaved: () => void;
}) {
  const [baseURL, setBaseURL] = useState("");
  const [managed, setManaged] = useState(false);
  const { submit, saving, error, probe, probing, probeResult, clearProbe } =
    useOperatorRegistration();
  const busy = saving || probing;

  /** 读取表单声明，不发送测试结果或工作流样本。 */
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const values = new FormData(event.currentTarget);
    /** 从当前表单读取文本，统一裁去首尾空白。 */
    const value = (name: string) => String(values.get(name) ?? "").trim();
    const saved = await submit(
      managed
        ? {
            kind: "managed",
            form: {
              name: value("name"),
              model_id: value("model_id"),
              prompt: value("prompt"),
            },
          }
        : {
            kind: "http",
            form: {
              name: value("name"),
              base_url: baseURL.trim(),
            },
          },
    );
    if (saved) onSaved();
  }

  return (
    <Modal
      title="登记算子版本"
      description="系统自动分配标识和初始版本。大模型在登记时创建智能体和云环境，不启动 Session。"
      wide
      busy={busy}
      onClose={onClose}
    >
      <form onSubmit={(event) => void save(event)}>
        <fieldset className="operator-form" disabled={busy}>
          <label>
            算子类型
            <select
              value={managed ? "managed" : "http"}
              onChange={(event) =>
                setManaged(event.currentTarget.value === "managed")
              }
            >
              <option value="http">普通 API 算子</option>
              <option value="managed">大模型算子</option>
            </select>
          </label>
          <label>
            算子名称
            <input name="name" data-initial-focus required maxLength={160} />
          </label>
          {managed ? (
            <>
              <ManagedModelSelect />
              <label className="operator-form-wide">
                系统提示词
                <textarea name="prompt" required maxLength={16000} rows={5} />
              </label>
              <p className="operator-form-hint operator-form-wide">
                使用 <Link href="/admin/managed-agents">AI智能体</Link>{" "}
                的平台连接。
              </p>
            </>
          ) : (
            <>
              <h3 className="operator-section operator-form-wide">服务连接</h3>
              <label className="operator-form-wide">
                Base URL
                <input
                  name="base_url"
                  type="url"
                  required
                  maxLength={2048}
                  placeholder="https://operators.example.com/quality"
                  aria-describedby="operator-connection-hint"
                  value={baseURL}
                  onChange={(event) => {
                    setBaseURL(event.target.value);
                    clearProbe();
                  }}
                />
              </label>
              <p
                id="operator-connection-hint"
                className="operator-form-hint operator-form-wide"
              >
                填写公网 HTTPS
                服务前缀，不含调用路径或凭证。测试只访问该前缀下的
                /healthz，不执行算子。
              </p>
              <div className="operator-form-wide">
                <button
                  type="button"
                  disabled={!baseURL.trim()}
                  onClick={() => void probe(baseURL.trim())}
                >
                  {probing ? "测试中…" : "测试连接"}
                </button>
                {probing && (
                  <Feedback kind="loading">正在检查健康接口…</Feedback>
                )}
                {probeResult?.ok && (
                  <p role="status">连接正常。此测试不验证算子执行。</p>
                )}
                {probeResult && !probeResult.ok && (
                  <Feedback kind="error">{probeResult.message}</Feedback>
                )}
              </div>
            </>
          )}
          <h3 className="operator-section operator-form-wide">输入与输出</h3>
          <p className="operator-form-hint operator-form-wide">
            输入一个 LeRobot V3 数据集，输出一个新的 LeRobot V3 数据集。
          </p>
          <div className="modal-actions operator-form-wide">
            <button type="button" onClick={onClose}>
              取消
            </button>
            <button
              type="submit"
              className="primary"
              disabled={!managed && !baseURL.trim()}
            >
              {saving ? "登记中…" : managed ? "创建智能体并登记" : "登记版本"}
            </button>
          </div>
        </fieldset>
        {error && <Feedback kind="error">{error}</Feedback>}
      </form>
    </Modal>
  );
}
