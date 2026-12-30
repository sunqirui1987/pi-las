/** 管理单次上传和取消，只有正在显示的选择可以回填草稿。 */
import { useEffect, useRef, useState } from "react";
import { listLocations } from "../../adapters/datasets/datasets";
import { uploadTestMedia } from "../../adapters/operators/test-media";
import { ApiError } from "../../adapters/shared/http";
import { useResource } from "../shared/use-resource";

const maxBytes = 256 * 1024 * 1024;

/** 对话框打开后才读取共享根，失败保留已选文件，重试由成员主动触发。 */
export function useTestUpload(
  accept: string,
  onUploaded: (address: string, name: string) => void,
) {
  const locations = useResource(listLocations);
  const roots = locations.value?.items ?? [];
  const [source, setSource] = useState("");
  const [file, setFile] = useState<File>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const current = useRef<AbortController | undefined>(undefined);
  const selected = source || (roots.length === 1 ? roots[0].connection_id : "");

  useEffect(() => {
    return () => {
      current.current?.abort();
      current.current = undefined;
    };
  }, []);

  /** 本地预检只改善反馈，服务端还会独立校验大小、类型和目录授权。 */
  function chooseFile(files: FileList | null) {
    setFile(undefined);
    setError("");
    if (files && files.length > 1) {
      setError("每个地址一次只能选择一个文件。");
      return;
    }
    const next = files?.[0];
    if (!next) {
      return;
    }
    const extension = next.name.slice(next.name.lastIndexOf(".")).toLowerCase();
    if (!accept.split(",").includes(extension)) {
      setError("请选择以下格式的文件 " + accept);
      return;
    }
    if (!next.size || next.size > maxBytes) {
      setError("文件不能为空，大小不能超过 256 MiB。");
      return;
    }
    setFile(next);
  }

  /** 不自动重传，避免上一次结果不明时重复写入。 */
  async function upload() {
    if (!selected || !file || current.current) {
      return;
    }
    const request = new AbortController();
    current.current = request;
    setBusy(true);
    setError("");
    try {
      const format = file.name
        .slice(file.name.lastIndexOf(".") + 1)
        .toLowerCase();
      const result = await uploadTestMedia(
        selected,
        file,
        format,
        request.signal,
      );
      if (!request.signal.aborted) {
        onUploaded(result.url, file.name);
      }
    } catch (cause) {
      if (!request.signal.aborted) {
        setError(
          cause instanceof ApiError
            ? cause.message
            : "上传中断，请检查网络后重试。",
        );
      }
    } finally {
      if (current.current === request) {
        current.current = undefined;
        setBusy(false);
      }
    }
  }

  /** 终止本次请求，即使响应已经在途中也不再替换输入。 */
  function cancel() {
    current.current?.abort();
    current.current = undefined;
  }

  return {
    locations,
    roots,
    selected,
    setSource,
    file,
    chooseFile,
    busy,
    error,
    upload,
    cancel,
  };
}
