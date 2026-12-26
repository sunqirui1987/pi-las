/** 读取单个目录的分页；切换目录或关闭时取消该目录的请求。 */
import { useCallback, useEffect, useRef, useState } from "react";
import type { DatasetLocation } from "../../adapters/datasets/datasets";
import type { RecordingDirectorySource } from "./recording-directory";
import { useResource } from "../shared/use-resource";

/** 累积当前层结果，失败后保留已列出的目录并允许重试。 */
export function useDirectoryPages(
  location: DatasetLocation,
  listChildren: RecordingDirectorySource["listChildren"],
) {
  const { bucket, connection_id, prefix } = location;
  const load = useCallback(
    (signal: AbortSignal) =>
      listChildren({ bucket, connection_id, prefix }, "", signal),
    [bucket, connection_id, prefix, listChildren],
  );
  const first = useResource(load);
  const [more, setMore] = useState<{ prefixes: string[]; marker?: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const active = useRef<AbortController | null>(null);
  const marker = more ? more.marker : first.value?.marker;
  const prefixes = Array.from(
    new Set([...(first.value?.prefixes ?? []), ...(more?.prefixes ?? [])]),
  );

  useEffect(() => () => active.current?.abort(), []);

  /** 对同一游标只启动一次请求；成功后合并子目录。 */
  async function loadMore() {
    if (!marker || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setError("");
    try {
      const page = await listChildren(location, marker, controller.signal);
      if (controller.signal.aborted) return;
      setMore({
        prefixes: [...(more?.prefixes ?? []), ...page.prefixes],
        marker: page.marker,
      });
    } catch (failure) {
      if (!controller.signal.aborted) {
        setError(
          failure instanceof Error ? failure.message : "读取目录失败，请重试。",
        );
      }
    } finally {
      if (!controller.signal.aborted) {
        active.current = null;
        setBusy(false);
      }
    }
  }

  return { prefixes, marker, first, busy, error, loadMore };
}
