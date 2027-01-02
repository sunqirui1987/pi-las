/** 样本库只为可见行取一帧。解码完成后释放视频，画布仅保留缩小的像素。 */
import { useEffect, useRef } from "react";
import {
  getDatasetVideo,
  type PreviewSample,
} from "../../adapters/datasets/datasets";

async function drawThumbnail(
  id: string,
  sample: PreviewSample,
  canvas: HTMLCanvasElement,
  signal: AbortSignal,
) {
  const camera = sample.episode.cameras[0];
  const source = await getDatasetVideo(id, sample, camera.camera_key, signal);
  signal.throwIfAborted();
  const video = document.createElement("video");
  const url =
    source instanceof Blob
      ? URL.createObjectURL(source)
      : source.play_url + "#t=" + camera.from_seconds;
  try {
    await new Promise<void>((resolve, reject) => {
      signal.addEventListener("abort", () => reject(signal.reason), {
        once: true,
      });
      video.muted = true;
      video.playsInline = true;
      video.preload = "metadata";
      video.onerror = reject;
      video.onloadedmetadata = () => {
        video.currentTime = camera.from_seconds;
      };
      video.onseeked = () => resolve();
      video.src = url;
    });
    signal.throwIfAborted();
    const context = canvas.getContext("2d");
    if (!context || !video.videoWidth || !video.videoHeight) return;
    const scale = Math.max(
      canvas.width / video.videoWidth,
      canvas.height / video.videoHeight,
    );
    const width = video.videoWidth * scale;
    const height = video.videoHeight * scale;
    context.drawImage(
      video,
      (canvas.width - width) / 2,
      (canvas.height - height) / 2,
      width,
      height,
    );
    canvas.dataset.ready = "true";
  } finally {
    video.removeAttribute("src");
    video.load();
    if (source instanceof Blob) URL.revokeObjectURL(url);
  }
}

/** 同一列表串行取图，滚过的行跳过，翻页、筛选和卸载取消旧请求。 */
export function useEpisodeThumbnails(id: string, samples: PreviewSample[]) {
  const list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    if (!list.current || typeof IntersectionObserver === "undefined") return;
    const controller = new AbortController();
    const pending = new Set<HTMLCanvasElement>();
    let running = false;
    async function drain() {
      if (running) return;
      running = true;
      for (const canvas of pending) {
        pending.delete(canvas);
        if (controller.signal.aborted) break;
        const sample = samples[Number(canvas.dataset.index)];
        try {
          await drawThumbnail(
            id,
            sample,
            canvas,
            AbortSignal.any([controller.signal, AbortSignal.timeout(12000)]),
          );
        } catch {
          // 缩略图不可用时，保留机位图标，播放和重试仍由主播放器负责。
        }
        observer.unobserve(canvas);
      }
      running = false;
    }
    const observer = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        const canvas = entry.target as HTMLCanvasElement;
        if (entry.isIntersecting) pending.add(canvas);
        else pending.delete(canvas);
      }
      void drain();
    });
    list.current
      .querySelectorAll("canvas:not([data-ready])")
      .forEach((canvas) => observer.observe(canvas));
    return () => {
      controller.abort();
      observer.disconnect();
    };
  }, [id, samples]);
  return list;
}
