/** 管理逐次媒体外发确认；选项切换与提交都会撤销确认。 */
"use client";

import { useState, type FormEvent } from "react";
import type { ModelTestSelection } from "../../adapters/admin/model-tests";
import { useModelTestSource } from "./use-model-test-source";

/** 将确认绑定到实际提交的样本修订、相机及结果区。 */
export function useModelTestForm(
  initialSelection: Partial<ModelTestSelection> | undefined,
  busy: boolean,
  start: (selection: ModelTestSelection) => Promise<void>,
) {
  const source = useModelTestSource(initialSelection);
  const selection = source.selection;
  const confirmationKey = selection ? JSON.stringify(selection) : "";
  const [confirmedKey, setConfirmedKey] = useState("");
  const ready = Boolean(confirmationKey) && confirmedKey === confirmationKey;

  /** 只确认当前选择；数据修订变化后旧确认自然失效。 */
  function confirm(checked: boolean) {
    setConfirmedKey(checked ? confirmationKey : "");
  }

  /** 切回以前选择也需要重新确认。 */
  function changesSelection(select: (value: string) => void) {
    return (value: string) => {
      select(value);
      setConfirmedKey("");
    };
  }

  /** 受理失败时可复用幂等键，但必须重新确认。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!ready || !selection || busy) {
      return;
    }
    setConfirmedKey("");
    void start(selection);
  }

  return {
    source: {
      ...source,
      selectDataset: changesSelection(source.selectDataset),
      selectSample: changesSelection(source.selectSample),
      selectCamera: changesSelection(source.selectCamera),
      selectTarget: changesSelection(source.selectTarget),
    },
    ready,
    confirm,
    submit,
  };
}
