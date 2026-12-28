/** 大模型连接页呈现配置状态和管理员填写的连接参数。 */
"use client";

import { Cable, CircleCheck, CircleDashed, Info } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useModelConnectionSettings } from "./use-model-connection-settings";

const modelinkBaseURL = "https://api.modelink.ai/v1";

/** 管理员配置代码算子共用的 OpenAI 兼容连接。 */
export function ModelConnectionSettings() {
  const { resource, settings, saved, error, saving, submit, clearFeedback } =
    useModelConnectionSettings();
  const [draftURL, setDraftURL] = useState<string>();
  const [draftModel, setDraftModel] = useState<string>();
  const baseURL = draftURL ?? settings?.base_url ?? "";
  const defaultModel = draftModel ?? settings?.default_model ?? "";
  // 网关保存时会移除地址末尾的斜杠；这种编辑无需更换密钥。
  const trimmedURL = baseURL.trim();
  const normalizedURL = trimmedURL.endsWith("/")
    ? trimmedURL.slice(0, -1)
    : trimmedURL;
  const addressChanged = normalizedURL !== settings?.base_url;
  const keyRequired = !settings?.configured || addressChanged;
  const StatusIcon = settings?.configured ? CircleCheck : CircleDashed;

  /** 填入可编辑的地址，等待管理员提交。 */
  function editAddress(value: string) {
    setDraftURL(value);
    clearFeedback();
  }

  /** 只在提交时读取密钥，成功后清空输入，不写入浏览器存储。 */
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = new FormData(form);
    const success = await submit({
      base_url: baseURL,
      api_key: String(values.get("api_key") ?? ""),
      default_model: defaultModel,
    });
    if (success) {
      const key = form.elements.namedItem("api_key");
      if (key instanceof HTMLInputElement) {
        key.value = "";
      }
      setDraftURL(undefined);
      setDraftModel(undefined);
    }
  }

  return (
    <div className="admin-workspace model-connection">
      <PageHeading
        title="大模型配置"
        description="管理工作台算子共用的 OpenAI 兼容接口。"
      />
      <ResourceFeedback {...resource} />
      {settings && (
        <form
          className="card model-connection-card"
          aria-labelledby="model-connection-title"
          onSubmit={(event) => void save(event)}
        >
          <header className="model-connection-header">
            <span className="feature-icon">
              <Cable size={20} aria-hidden />
            </span>
            <h2 id="model-connection-title">模型接口</h2>
            <span
              className={
                "pill " +
                (settings.configured ? "pill-active" : "pill-disabled")
              }
            >
              <StatusIcon size={14} aria-hidden />
              {settings.configured ? "已配置" : "未配置"}
            </span>
          </header>
          <fieldset
            className="admin-settings model-connection-fields"
            disabled={saving}
          >
            <div className="model-connection-field">
              <div className="model-connection-label-row">
                <label htmlFor="model-base-url">API Base URL</label>
                <button
                  className="model-connection-preset"
                  type="button"
                  onClick={() => editAddress(modelinkBaseURL)}
                >
                  填入 Modelink 地址
                </button>
              </div>
              <input
                id="model-base-url"
                name="base_url"
                type="url"
                required
                value={baseURL}
                onChange={(event) => editAddress(event.target.value)}
                placeholder={modelinkBaseURL}
                aria-describedby="model-base-url-hint"
                spellCheck={false}
              />
              <p id="model-base-url-hint" className="model-connection-hint">
                填写 HTTPS 接口前缀，保留服务要求的版本路径，例如 /v1。
              </p>
            </div>
            <div className="model-connection-field">
              <label htmlFor="default-video-model">默认视频模型（选填）</label>
              <input
                id="default-video-model"
                value={defaultModel}
                maxLength={128}
                spellCheck={false}
                aria-describedby="default-video-model-hint"
                onChange={(event) => {
                  setDraftModel(event.target.value);
                  clearFeedback();
                }}
              />
              <p
                id="default-video-model-hint"
                className="model-connection-hint"
              >
                填写此接口实际支持的视频模型名称或 ID，用于预填算子的请求示例。
              </p>
            </div>
            <div className="model-connection-field">
              <label htmlFor="model-api-key">API Key</label>
              <input
                id="model-api-key"
                name="api_key"
                type="password"
                autoComplete="new-password"
                required={keyRequired}
                maxLength={4096}
                placeholder="输入 API Key"
                aria-describedby="model-api-key-hint"
                onChange={clearFeedback}
              />
              <p id="model-api-key-hint" className="model-connection-hint">
                {keyRequired
                  ? "首次配置或更换地址时，需填写对应的 API Key。"
                  : "密钥已保存且不会回显。留空可保留原密钥。"}
              </p>
            </div>
            {error && <Feedback kind="error">{error}</Feedback>}
            <div className="model-connection-actions">
              <button className="primary" type="submit">
                {saving ? "保存中…" : "保存大模型配置"}
              </button>
              <span role="status">{saved && "配置已保存。"}</span>
            </div>
          </fieldset>
          <p className="model-connection-note">
            <Info size={16} aria-hidden />
            <span>
              保存时不会调用模型。更换地址或密钥后，请到算子详情重新测试。
            </span>
          </p>
        </form>
      )}
    </div>
  );
}
