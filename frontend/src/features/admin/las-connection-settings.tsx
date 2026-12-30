/** 管理员在此查看和修改北京地域的 LAS 凭证。 */
"use client";

import { Cloud, Info } from "lucide-react";
import Link from "next/link";
import { useState, type FormEvent } from "react";
import {
  readLASSettings,
  saveLASSettings,
} from "../../adapters/admin/las-connection";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useConnectionSettings } from "./use-connection-settings";

/** 打开和保存后显示服务端已保存的密钥，编辑中的草稿只留在当前表单。 */
export function LASConnectionSettings() {
  const { resource, settings, saved, error, saving, submit, clearFeedback } =
    useConnectionSettings(readLASSettings, saveLASSettings);
  const [draftKey, setDraftKey] = useState<string>();
  const savedKey = settings?.las_default_api_key ?? "";
  const lasKey = draftKey ?? savedKey;
  const canSave = Boolean(lasKey.trim()) && lasKey.trim() !== savedKey;

  /** 只发送管理员本次填写的密钥，失败时保留草稿供重试。 */
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canSave) {
      return;
    }
    const success = await submit({
      las_default_api_key: lasKey.trim(),
    });
    if (success) {
      setDraftKey(undefined);
    }
  }

  return (
    <div className="admin-workspace model-connection">
      <PageHeading
        title="火山数据湖"
        description="为具身数据预检和视觉深度估计配置共享凭证。"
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
                type="text"
                autoComplete="off"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                required
                maxLength={4096}
                value={lasKey}
                onChange={(event) => setDraftKey(event.target.value)}
                placeholder="输入火山数据湖 API Key"
                aria-describedby="las-hint"
              />
              <p id="las-hint" className="model-connection-hint">
                更换密钥只对新任务生效，请等运行中的任务结束后再更换。
              </p>
            </div>
            {error && <Feedback kind="error">{error}</Feedback>}
            <div className="model-connection-actions">
              <button type="submit" className="primary" disabled={!canSave}>
                {saving ? "保存中…" : "保存火山数据湖配置"}
              </button>
              <span role="status">{saved && "配置已保存。"}</span>
              {saved && <Link href="/operators">返回算子广场 →</Link>}
            </div>
          </fieldset>
          <p className="model-connection-note">
            <Info size={16} aria-hidden />
            <span>
              密钥加密保存，仅平台管理员可在此查看。保存不会调用云服务。成员可以在算子详情直接运行，实际调用可能产生费用。
            </span>
          </p>
        </form>
      )}
    </div>
  );
}
