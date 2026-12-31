/** 同一录制的所有通道共用相对接收时钟，切换通道不会重置播放位置。 */
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  readRecordingPart,
  type RecordingIndex,
  type RecordingStream,
} from "../../adapters/datasets/recording";
import { observation } from "../../adapters/datasets/ros-message";
import { useResource } from "../shared/use-resource";

/** 从时间有序的序列定位不晚于当前位置的最后一个元素。 */
function atTime<T>(items: T[], seconds: number, time: (item: T) => number) {
  let lo = 0;
  let hi = items.length;
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (time(items[mid]) <= seconds) {
      lo = mid + 1;
    } else {
      hi = mid;
    }
  }
  return items[lo - 1] as T | undefined;
}

/** 单个活动通道只保留当前分片，跨片或切换录制时取消旧请求。 */
export function useRecordingFrame(
  id: string,
  stream: RecordingStream,
  seconds: number,
) {
  const part =
    atTime(stream.parts, seconds, (p) => Number(p.start_ns) / 1e9) ??
    stream.parts[0];
  const load = useCallback(
    (signal: AbortSignal) =>
      readRecordingPart(id, stream.key, part.seq, signal),
    [id, stream.key, part.seq],
  );
  const resource = useResource(load);
  const sample =
    resource.value && atTime(resource.value, seconds, (s) => s.seconds);
  const frame = useMemo(
    () => sample && observation(stream, sample),
    [stream, sample],
  );
  return { resource, frame, stamp: sample?.seconds };
}

/** 用真实经过时间推进播放位置，暂停或卸载时清理回调。 */
export function useRecordingPlayback(index: RecordingIndex) {
  const duration = Number(index.duration_ns) / 1e9;
  const [seconds, seek] = useState(() =>
    Math.max(
      ...index.streams.map((stream) => Number(stream.parts[0].start_ns) / 1e9),
    ),
  );
  const [playing, play] = useState(false);
  useEffect(() => {
    if (!playing) {
      return;
    }
    let previous = performance.now();
    const timer = window.setInterval(() => {
      const now = performance.now();
      const elapsed = (now - previous) / 1000;
      previous = now;
      seek((value) => Math.min(duration, value + elapsed));
    }, 33);
    return () => window.clearInterval(timer);
  }, [playing, duration]);
  useEffect(() => {
    if (seconds >= duration) {
      play(false);
    }
  }, [seconds, duration]);

  /** 到达结尾时重新从录制起点播放。 */
  function toggle() {
    if (seconds >= duration) {
      seek(0);
    }
    play(!playing);
  }

  /** 手动定位后停在选中位置，便于对照相邻消息。 */
  function scrub(value: number) {
    play(false);
    seek(value);
  }
  return { seconds, duration, playing, toggle, scrub };
}
