/** 管理员在此维护北京地域的 LAS 及方舟凭证，不读取明文密钥。 */
"use client";

import { Cloud, Info } from "lucide-react";
import { useState, type FormEvent } from "react";
import {
  readLASSettings,
  saveLASSettings,
} from "../../adapters/admin/las-connection";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useConnectionSettings } from "./use-connection-settings";

/** 密钥保存在当前页面的草稿中，提交成功即清空。 */
export function LASConnectionSettings() {
  const { resource, settings, saved, error, saving, submit, clearFeedback } =
    useConnectionSettings(readLASSettings, saveLASSettings);
  const [lasKey, setLASKey] = useState("");
  const [arkKey, setArkKey] = useState("");

  /** 只发送管理员本次填写的密钥，失败时保留草稿供重试。 */
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const success = await submit({
      las_default_api_key: lasKey.trim(),
      ark_api_key: arkKey.trim(),
    });
    if (success) {
      setLASKey("");
      setArkKey("");
    }
  }

  return (
    <div className="admin-workspace model-connection">
      <PageHeading
        title="火山数据湖"
        description="为隐私信息打码、具身数据预检、视觉深度估计配置共享凭证。"
      />
      <ResourceFeedback {...resource} />
      {settings && (
        <form
          className="card model-connection-card"
          aria-labelledby="las-title"
          onSubmit={save}
          onChange={clearFeedback}
        >
          <header className="model-connection-header">
            <span className="feature-icon">
              <Cloud size={20} aria-hidden />
            </span>
            <h2 id="las-title">LAS · 北京</h2>
            <span
              className={
                settings.configured ? "pill pill-active" : "pill pill-disabled"
              }
            >
              {settings.configured ? "已配置" : "未配置"}
            </span>
          </header>
          <fieldset className="admin-settings" disabled={saving}>
            <div className="model-connection-field">
              <label htmlFor="las-key">LAS_DEFAULT_API_KEY</label>
              <input
                id="las-key"
                type="password"
                autoComplete="new-password"
                spellCheck={false}
                required={!settings.configured}
                maxLength={4096}
                value={lasKey}
                onChange={(event) => setLASKey(event.target.value)}
                placeholder={
                  settings.configured
                    ? "已保存，留空保留原密钥"
                    : "输入火山数据湖 API Key"
                }
                aria-describedby="las-hint"
              />
              <p id="las-hint" className="model-connection-hint">
                三个算子均使用此密钥。更换后需逐个重新验证。
              </p>
            </div>
            <div className="model-connection-field">
              <label htmlFor="ark-key">Ark API Key（选填）</label>
              <input
                id="ark-key"
                type="password"
                autoComplete="new-password"
                spellCheck={false}
                maxLength={4096}
                value={arkKey}
                onChange={(event) => setArkKey(event.target.value)}
                placeholder={
                  settings.ark_configured
                    ? "已保存，留空保留原密钥"
                    : "输入火山方舟 API Key"
                }
                aria-describedby="ark-hint"
              />
              <p id="ark-hint" className="model-connection-hint">
                具身数据预检的自定义视觉规则需要此密钥。更换后只需重新验证预检。
              </p>
            </div>
            {error && <Feedback kind="error">{error}</Feedback>}
            <div className="model-connection-actions">
              <button
                type="submit"
                className="primary"
                disabled={!lasKey.trim() && !arkKey.trim()}
              >
                {saving ? "保存中…" : "保存火山数据湖配置"}
              </button>
              <span role="status">{saved && "配置已保存。"}</span>
            </div>
          </fieldset>
          <p className="model-connection-note">
            <Info size={16} aria-hidden />
            <span>
              密钥加密保存，页面不回显。保存不会调用云服务。请在算子详情运行在线测试，实际调用可能产生费用。
            </span>
          </p>
        </form>
      )}
    </div>
  );
}
