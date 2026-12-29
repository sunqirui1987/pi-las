/** 管理连接设置的加载、并发保护和保存反馈。 */
"use client";

import { useRef, useState } from "react";
import { useResource } from "../shared/use-resource";

/** 按配置页注入读写方法，成功后只持有当前管理接口的返回值。 */
export function useConnectionSettings<View, Input>(
  read: (signal: AbortSignal) => Promise<View>,
  save: (input: Input) => Promise<View>,
) {
  const resource = useResource(read);
  const [latestSettings, setLatestSettings] = useState<View>();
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
  async function submit(input: Input) {
    if (active.current) {
      return false;
    }
    active.current = true;
    setSaving(true);
    clearFeedback();
    try {
      setLatestSettings(await save(input));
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
