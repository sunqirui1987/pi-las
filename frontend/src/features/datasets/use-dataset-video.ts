/** 管理单个机位的直链续签和托管文件的临时内存地址。 */
import { useEffect, useRef, useState } from "react";
import {
  getDatasetVideo,
  getDepthVideo,
  type PreviewSample,
} from "../../adapters/datasets/datasets";
import { ApiError } from "../../adapters/shared/http";

/** 媒体失败独立于索引，修订变化时需要重读列表。 */
type VideoState = {
  url?: string;
  expiresAt?: number;
  error?: string;
  stale?: boolean;
};

/** 在到期前准备好下一条地址，已缓冲的播放不因定时续签而重启。 */
const renewalLeadMs = 30_000;

/** 每个挂载的机位独立续签，切换样本或机位即取消旧请求。 */
export function useDatasetVideo(
  id: string,
  sample: PreviewSample,
  cameraKey: string,
  depth = false,
) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<VideoState>({});
  const pending = useRef<VideoState | undefined>(undefined);
  const refreshing = useRef(false);

  useEffect(() => {
    const controller = new AbortController();
    let blobURL: string | undefined;
    let timer: number | undefined;
    pending.current = undefined;

    /** 首次加载立即展示。续签保留新地址，只在旧地址失效时换源。 */
    async function load(renewing: boolean) {
      try {
        const source = await (depth ? getDepthVideo : getDatasetVideo)(
          id,
          sample,
          cameraKey,
          controller.signal,
        );
        if (controller.signal.aborted) {
          return;
        }
        if (source instanceof Blob) {
          blobURL = URL.createObjectURL(source);
          setState({ url: blobURL });
          return;
        }
        const expiresAt = source.expires_at * 1000;
        const next = {
          url:
            source.play_url +
            "#t=" +
            source.from_seconds +
            "," +
            source.to_seconds,
          expiresAt,
        };
        if (renewing) {
          pending.current = next;
        } else {
          setState(next);
        }
        // 浏览器时钟偏差不能触发紧密重试。
        const delay = Math.max(
          renewalLeadMs,
          expiresAt - Date.now() - renewalLeadMs,
        );
        timer = window.setTimeout(() => void load(true), delay);
      } catch (error) {
        if (controller.signal.aborted) {
          return;
        }
        if (
          renewing &&
          !(
            error instanceof ApiError &&
            [401, 403, 404, 409].includes(error.status)
          )
        ) {
          // 短暂断网时继续使用已缓冲的视频，下次需要读取时重新申请。
          return;
        }
        setState({
          error:
            error instanceof Error ? error.message : "视频读取失败，请重试。",
          stale: error instanceof ApiError && error.status === 409,
        });
      }
    }

    void load(false);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      if (blobURL) {
        URL.revokeObjectURL(blobURL);
      }
    };
  }, [id, sample, cameraKey, attempt, depth]);

  /** 手动重试时重新校验工作台权限和来源。 */
  function retry() {
    refreshing.current = false;
    setState({});
    setAttempt((previous) => previous + 1);
  }

  /** 休眠或长时间暂停后需要新 Range 时，切换到已续签的地址或即时申请。 */
  function playbackFailed() {
    if (
      state.expiresAt &&
      Date.now() >= state.expiresAt - renewalLeadMs &&
      !refreshing.current
    ) {
      refreshing.current = true;
      if (
        pending.current?.expiresAt &&
        pending.current.expiresAt > Date.now()
      ) {
        setState(pending.current);
        pending.current = undefined;
      } else {
        setAttempt((previous) => previous + 1);
      }
      return;
    }
    setState({
      error: depth
        ? "深度画面暂时无法加载，原产物可能已过期。"
        : "浏览器无法播放此视频，请重新加载。",
    });
  }

  /** 新地址读到元数据后允许下一轮过期恢复。 */
  function loaded() {
    refreshing.current = false;
  }

  return { ...state, retry, playbackFailed, loaded };
}
