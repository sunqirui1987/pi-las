"use client";

import { useRef, useState } from "react";
import {
  readAgentSettings,
  saveAgentSettings,
  type AgentSettingsInput,
  type AgentSettingsView,
} from "../../adapters/admin/agent-settings";
import { useResource } from "../shared/use-resource";

/** 统一管理脱敏读取、保存状态及返回的最新配置。 */
export function useAgentSettings() {
  const resource = useResource(readAgentSettings);
  const [saved, setSaved] = useState<AgentSettingsView>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const active = useRef(false);

  /** 同一表单只允许一个写入；错误时保留用户输入。 */
  async function submit(input: AgentSettingsInput) {
    if (active.current) return false;
    active.current = true;
    setSaving(true);
    setError("");
    try {
      setSaved(await saveAgentSettings(input));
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
    settings: saved ?? resource.value,
    saved: Boolean(saved),
    error,
    saving,
    submit,
  };
}
