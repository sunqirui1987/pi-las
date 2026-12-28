/** 大模型连接表单通过管理适配器读取和保存连接。 */
"use client";

import { useRef, useState } from "react";
import {
  readModelConnectionSettings,
  saveModelConnectionSettings,
  type ModelConnectionSettingsInput,
  type ModelConnectionSettingsView,
} from "../../adapters/admin/model-connection-settings";
import { useResource } from "../shared/use-resource";

/** 管理管理员表单的回填和保存状态，配置仅保存在当前页面内存。 */
export function useModelConnectionSettings() {
  const resource = useResource(readModelConnectionSettings);
  const [latestSettings, setLatestSettings] =
    useState<ModelConnectionSettingsView>();
  const [saved, setSaved] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const active = useRef(false);

  /** 编辑或重新提交时清除上次操作的提示，保留服务端配置状态。 */
  function clearFeedback() {
    setError("");
    setSaved(false);
  }

  /** 同一表单只允许一个写入；错误时保留用户输入。 */
  async function submit(input: ModelConnectionSettingsInput) {
    if (active.current) {
      return false;
    }
    active.current = true;
    setSaving(true);
    clearFeedback();
    try {
      setLatestSettings(await saveModelConnectionSettings(input));
      setSaved(true);
      return true;
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "保存失败，请重试。",
      );
      return false;
    } finally {
      active.current = false;
      setSaving(false);
    }
  }

  return {
    resource,
    settings: latestSettings ?? resource.value,
    saved,
    error,
    saving,
    submit,
    clearFeedback,
  };
}
