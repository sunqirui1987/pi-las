"use client";

import type { FormEvent } from "react";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useAgentSettings } from "./use-agent-settings";

/** 平台只保存连接；登记算子时才创建智能体。 */
export function AgentSettings() {
  const { resource, settings, saved, error, saving, submit } =
    useAgentSettings();

  /** 只在提交时读取密钥，成功后清空输入，不写入浏览器存储。 */
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = new FormData(form);
    const success = await submit({
      base_url: String(values.get("base_url") ?? ""),
      api_key: String(values.get("api_key") ?? ""),
    });
    if (success) {
      const key = form.elements.namedItem("api_key");
      if (key instanceof HTMLInputElement) key.value = "";
    }
  }

  return (
    <div className="admin-workspace">
      <PageHeading
        title="AI智能体"
        description="保存七牛平台连接。登记大模型算子时再选择模型并创建智能体。"
      />
      <ResourceFeedback {...resource} />
      {settings && (
        <form className="card" onSubmit={(event) => void save(event)}>
          <div role="status">
            {saved
              ? "配置已保存。"
              : settings.configured
                ? "已保存平台配置。"
                : "尚未配置。"}
          </div>
          <p className="muted">
            保存不会创建智能体或发起对话。{" "}
            <a href="https://developer.qiniu.com/products/managed-agents/api-conventions">
              查看七牛区域地址与鉴权说明
            </a>
          </p>
          <fieldset className="admin-settings admin-grid" disabled={saving}>
            <label>
              七牛区域
              <select
                name="base_url"
                required
                defaultValue={settings.base_url || "https://agent.qiniuapi.com"}
              >
                <option value="https://agent.qiniuapi.com">华东</option>
                <option value="https://agent.sufyapi.com">美西</option>
              </select>
            </label>
            <label>
              AGENTAPI_API_KEY
              <input
                name="api_key"
                type="password"
                autoComplete="new-password"
                required={!settings.configured}
                maxLength={4096}
                placeholder={
                  settings.configured
                    ? "留空保留；更换地址时需重填"
                    : "填写七牛 AGENTAPI_API_KEY"
                }
              />
            </label>
            <div className="admin-form-actions">
              <button className="primary" type="submit">
                {saving ? "保存中…" : "保存平台配置"}
              </button>
            </div>
          </fieldset>
          {error && <Feedback kind="error">{error}</Feedback>}
        </form>
      )}
    </div>
  );
}
