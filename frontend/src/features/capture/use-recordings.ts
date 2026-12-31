/** 管理列表刷新、API Key 关联与原始数据集登记。录制只传公开编号。 */
import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  createRecording,
  controlReceiver,
  deleteRecording,
  listRecordings,
  registerRecording,
  type Recording,
} from "../../adapters/capture/captures";
import { useResource } from "../shared/use-resource";

/** 一次弹窗内沿用同一提交身份，修改参数后换键。 */
type Intent =
  { kind: "create" } | { kind: "register" | "delete"; row: Recording };

/** 仅有未结束的记录时订阅进度，读失败保留重试。 */
export function useRecordings() {
  const router = useRouter();
  const list = useResource(listRecordings);
  const [intent, setIntent] = useState<Intent>();
  const [name, setName] = useState("");
  const [recordingID, setRecordingID] = useState("");
  const [keyID, setKeyID] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submission = useRef<string | null>(null);
  const { value, refresh, error: readError } = list;
  useEffect(() => {
    if (
      readError ||
      !value?.some(
        (row) =>
          !["ABORTED", "EXPIRED", "SEALED", "FAILED"].includes(row.state),
      )
    ) {
      return;
    }
    const timer = window.setTimeout(refresh, 3000);
    return () => window.clearTimeout(timer);
  }, [value, refresh, readError]);

  /** 每次明确发起新操作时重置旧授权。 */
  function open(next?: Intent) {
    setIntent(next);
    setName(next?.kind === "register" ? next.row.name : "");
    setError("");
    setRecordingID("");
    setKeyID("");
    submission.current = null;
  }

  /** 提交失败保留输入，变更参数后不重放旧回执。 */
  function edit(value: string) {
    setName(value);
    setError("");
    submission.current = null;
  }

  /** 切换工作台 Key 时不重放原有创建请求。 */
  function selectKey(id: string) {
    setKeyID(id);
    setError("");
    submission.current = null;
  }
  /** 设备端从环境变量读取 Key，创建后仅提示录制编号。 */
  async function submit() {
    if (!intent || busy || !name.trim() || intent.kind === "delete") {
      return;
    }
    setBusy(true);
    setError("");
    try {
      submission.current ??= crypto.randomUUID();
      const key = submission.current;
      if (intent.kind === "create") {
        const row = await createRecording(name.trim(), keyID, key);
        setRecordingID(row.id);
        refresh();
      } else {
        const result = await registerRecording(intent.row.id, name.trim(), key);
        open();
        router.push("/datasets/" + encodeURIComponent(result.dataset_id));
      }
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "提交失败，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }

  /** 撤销与清理必须由用户逐次确认。 */
  async function remove() {
    if (intent?.kind !== "delete") {
      return;
    }
    submission.current ??= crypto.randomUUID();
    await deleteRecording(intent.row.id, submission.current);
    refresh();
  }
  const [controlError, setControlError] = useState("");
  const [controlling, setControlling] = useState("");
  const command = useRef<{ id: string; key: string; action: string } | null>(
    null,
  );
  /** 网关未确认停止前不预置封存状态，传输失败沿用原幂等键。 */
  async function control(id: string, action: "stop") {
    if (controlling) {
      return;
    }
    setControlling(id);
    setControlError("");
    try {
      if (command.current?.id !== id || command.current.action !== action) {
        command.current = { id, action, key: crypto.randomUUID() };
      }
      await controlReceiver(id, action, command.current.key);
      command.current = null;
    } catch (failure) {
      setControlError(
        failure instanceof Error ? failure.message : "接收器操作失败，请重试。",
      );
    } finally {
      refresh();
      setControlling("");
    }
  }
  return {
    control,
    controlError,
    controlling,
    list,
    intent,
    name,
    keyID,
    selectKey,
    recordingID,
    error,
    busy,
    open,
    edit,
    submit,
    remove,
  };
}
