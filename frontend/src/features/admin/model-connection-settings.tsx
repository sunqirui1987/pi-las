/** 大模型连接页呈现配置状态和管理员填写的连接参数。 */
"use client";

import { Cable, CircleCheck, CircleDashed, Info } from "lucide-react";
import Link from "next/link";
import { useState, type FormEvent } from "react";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import {
  readModelConnectionSettings,
  saveModelConnectionSettings,
} from "../../adapters/admin/model-connection-settings";
import { useConnectionSettings } from "./use-connection-settings";

const modelinkBaseURL = "https://api.modelink.ai/v1";

/** 比较地址时忽略首尾空格和一个末尾斜杠，与网关的前缀规则一致。 */
function connectionAddress(value: string) {
  return value.trim().replace(/\/$/, "");
}

/** 管理员配置代码算子共用的 OpenAI 兼容连接。 */
export function ModelConnectionSettings() {
  const { resource, settings, saved, error, saving, submit, clearFeedback } =
    useConnectionSettings(
      readModelConnectionSettings,
      saveModelConnectionSettings,
    );
  const [draftURL, setDraftURL] = useState<string>();
  const [draftModel, setDraftModel] = useState<string>();
  const [draftKey, setDraftKey] = useState<string>();
  const [keyVisible, setKeyVisible] = useState(false);
  const baseURL = draftURL ?? settings?.base_url ?? "";
  const defaultModel = draftModel ?? settings?.default_model ?? "";
  const normalizedURL = connectionAddress(baseURL);
  const addressChanged = normalizedURL !== settings?.base_url;
  const keyRequired = !settings?.configured || addressChanged;
  const savedKey = addressChanged ? "" : (settings?.api_key ?? "");
  const apiKey = draftKey ?? savedKey;
  const StatusIcon = settings?.configured ? CircleCheck : CircleDashed;

  /** 切换地址时丢弃上一个地址的密钥草稿，避免顺带提交给新接口。 */
  function editAddress(value: string) {
    if (connectionAddress(value) !== normalizedURL) {
      setDraftKey(undefined);
      setKeyVisible(false);
    }
    setDraftURL(value);
    clearFeedback();
  }

  /** 密钥未修改时保留现有连接修订，成功后回填服务端已保存的值。 */
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const success = await submit({
      base_url: baseURL,
      api_key: apiKey.trim() === savedKey ? "" : apiKey,
      default_model: defaultModel,
    });
    if (success) {
      setDraftKey(undefined);
      setDraftURL(undefined);
      setDraftModel(undefined);
      setKeyVisible(false);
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
              {settings.configured ? "连接已保存" : "未配置"}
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
                填写 HTTPS 接口前缀。Modelink 使用 /v1，无需填写
                /chat/completions。
              </p>
            </div>
            <div className="model-connection-field">
              <label htmlFor="default-video-model">默认视频模型（选填）</label>
              <input
                id="default-video-model"
                autoComplete="off"
                autoCapitalize="off"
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
              <div className="model-connection-label-row">
                <label htmlFor="model-api-key">API Key</label>
                <button
                  className="model-connection-preset"
                  type="button"
                  aria-controls="model-api-key"
                  onClick={() => setKeyVisible((visible) => !visible)}
                >
                  {keyVisible ? "隐藏 API Key" : "显示 API Key"}
                </button>
              </div>
              <input
                id="model-api-key"
                name="api_key"
                type={keyVisible ? "text" : "password"}
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                required={keyRequired}
                maxLength={4096}
                value={apiKey}
                placeholder="输入 API Key"
                aria-describedby="model-api-key-hint"
                onChange={(event) => {
                  setDraftKey(event.target.value);
                  clearFeedback();
                }}
              />
              <p id="model-api-key-hint" className="model-connection-hint">
                {keyRequired
                  ? "首次配置或更换地址时，需填写对应的 API Key。"
                  : "已填入保存的 API Key，可直接修改。留空会保留原密钥。"}
              </p>
            </div>
            {error && <Feedback kind="error">{error}</Feedback>}
            <div className="model-connection-actions">
              <button className="primary" type="submit">
                {saving ? "保存中…" : "保存大模型配置"}
              </button>
              <span role="status">{saved && "配置已保存。"}</span>
              {saved && <Link href="/operators">返回算子广场 →</Link>}
            </div>
          </fieldset>
          <p className="model-connection-note">
            <Info size={16} aria-hidden />
            <span>
              保存配置不会验证 API Key 或模型权限。成员可以在算子详情直接运行。
            </span>
          </p>
        </form>
      )}
    </div>
  );
}
