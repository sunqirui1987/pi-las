/** 管理一个机位的下载与内存播放地址，切换时取消并释放。 */
import { useEffect, useState } from "react";
import {
  getDatasetVideo,
  type PreviewSample,
} from "../../adapters/datasets/datasets";
import { ApiError } from "../../adapters/shared/http";

/** 媒体失败独立于索引，修订变化时需要重读列表。 */
type VideoState = {
  url?: string;
  error?: string;
  stale?: boolean;
};

/** 播放器按 Episode、修订和机位挂载；重试会丢弃上次片段。 */
export function useDatasetVideo(
  id: string,
  sample: PreviewSample,
  cameraKey: string,
) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<VideoState>({});

  useEffect(() => {
    const controller = new AbortController();
    let url: string | undefined;
    getDatasetVideo(id, sample, cameraKey, controller.signal).then(
      (clip) => {
        if (controller.signal.aborted) return;
        url = URL.createObjectURL(clip);
        setState({ url });
      },
      (error: unknown) => {
        if (controller.signal.aborted) return;
        setState({
          error:
            error instanceof Error ? error.message : "视频读取失败，请重试。",
          stale: error instanceof ApiError && error.status === 409,
        });
      },
    );
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [id, sample, cameraKey, attempt]);

  /** 重新获取当前片段，服务端会复核授权与修订。 */
  function retry() {
    setState({});
    setAttempt((previous) => previous + 1);
  }

  /** 将浏览器解码失败转换为可重试的页面反馈。 */
  function playbackFailed() {
    setState({ error: "浏览器无法播放此视频，请重新加载。" });
  }

  return { ...state, retry, playbackFailed };
}
