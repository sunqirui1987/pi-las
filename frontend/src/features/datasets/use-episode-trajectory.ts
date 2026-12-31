/** 轨迹与播放器共享帧号，跨窗口才重新读取 Parquet。 */
import { useCallback } from "react";
import {
  getEpisodeTrajectory,
  type PreviewSample,
} from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";

/** 片尾仍显示最后一帧，切换窗口时取消前一次未完成的请求。 */
export function useEpisodeTrajectory(
  id: string,
  sample: PreviewSample,
  time: number,
  windowSize: number,
) {
  const { length, fps } = sample.episode;
  const frame = Math.min(length - 1, Math.floor(time * fps + 1e-6));
  const start = Math.floor(frame / windowSize) * windowSize;
  const load = useCallback(
    (signal: AbortSignal) => getEpisodeTrajectory(id, sample, start, signal),
    [id, sample, start],
  );
  const resource = useResource(load);
  return { ...resource, frame, offset: frame - start };
}
