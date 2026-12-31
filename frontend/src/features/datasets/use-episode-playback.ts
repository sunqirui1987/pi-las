/** 用同一 Episode 相对时间控制当前加载的机位；源分片时间不参与同步。 */
import { useCallback, useEffect, useRef, useState } from "react";

/** 两个片段的画面有明显漂移时才重新定位，避免持续触发解码。 */
const driftTolerance = 0.15;

/** 绑定一组无原生控件的视频，用最长的可播片段作为播放时钟。 */
export function useEpisodePlayback(
  duration: number,
  fps: number,
  timelineOnly = false,
) {
  const videos = useRef(new Map<string, HTMLVideoElement>());
  const position = useRef(0);
  const speed = useRef(1);
  const running = useRef(false);
  const [time, setTime] = useState(0);
  const [rate, setRate] = useState(1);
  const [playing, setPlaying] = useState(false);
  const [ready, setReady] = useState(0);
  const [error, setError] = useState("");

  /** 只暂停本预览的片段，并保留时间点供切换机位或继续播放。 */
  const pause = useCallback(() => {
    running.current = false;
    setPlaying(false);
    for (const video of videos.current.values()) {
      video.pause();
    }
  }, []);

  /** 返回实际时长最长的已加载机位，短片段结束后仍可继续回放。 */
  function leader() {
    let master: HTMLVideoElement | undefined;
    for (const video of videos.current.values()) {
      if (!master || video.duration > master.duration) {
        master = video;
      }
    }
    return master;
  }

  // 视频的 timeupdate 频率低于采样率。跟随机位时钟刷新轨迹，纯数值录制才用单调时钟。
  useEffect(() => {
    if (!playing) {
      return;
    }
    let previous = performance.now();
    const timer = window.setInterval(
      () => {
        if (!running.current) {
          return;
        }
        const now = performance.now();
        const elapsed = (now - previous) / 1000;
        previous = now;
        const next = timelineOnly
          ? position.current + elapsed * speed.current
          : leader()?.currentTime;
        if (next === undefined) {
          return;
        }
        position.current = Math.min(next, duration);
        setTime(position.current);
        if (position.current >= duration) {
          pause();
        }
      },
      1000 / Math.min(60, Math.max(fps, 20)),
    );
    return () => window.clearInterval(timer);
  }, [duration, fps, pause, playing, timelineOnly]);

  /** 机位元数据就绪后从当前时间加入；移除时释放该元素。 */
  const attach = useCallback(
    (key: string, video: HTMLVideoElement) => {
      /** 元数据给出实际可寻址的片段时长。 */
      function align() {
        if (!Number.isFinite(video.duration) || video.duration <= 0) {
          return;
        }
        video.currentTime = Math.min(position.current, video.duration);
        video.playbackRate = speed.current;
        videos.current.set(key, video);
        setReady(videos.current.size);
        if (running.current && video.currentTime < video.duration) {
          void video.play().catch(() => {
            if (videos.current.get(key) === video && running.current) {
              setError("有机位未能加入播放，暂停后可重试。");
            }
          });
        }
      }

      if (video.readyState >= HTMLMediaElement.HAVE_METADATA) {
        align();
      } else {
        video.addEventListener("loadedmetadata", align, { once: true });
      }
      return () => {
        video.removeEventListener("loadedmetadata", align);
        video.pause();
        if (videos.current.get(key) === video) {
          videos.current.delete(key);
          setReady(videos.current.size);
          if (!videos.current.size && running.current) {
            pause();
          }
        }
      };
    },
    [pause],
  );

  /** 将滑杆目标限制在 Episode 内，每个机位各自停在片尾。 */
  function seek(seconds: number) {
    const target = Math.max(0, Math.min(seconds, duration));
    position.current = target;
    setTime(target);
    for (const video of videos.current.values()) {
      video.currentTime = Math.min(target, video.duration);
      if (running.current && target < video.duration && video.paused) {
        void video.play().catch(() => {
          if (running.current && video.isConnected) {
            setError("当前无法继续播放，请重试。");
            pause();
          }
        });
      }
    }
  }

  /** 逐帧定位以录制帧率为单位，先暂停以便检查当前画面。 */
  function step(delta: number) {
    pause();
    const last = Math.round(duration * fps) - 1;
    const current = Math.min(last, Math.floor(position.current * fps + 1e-6));
    seek(Math.min(last, current + delta) / fps);
  }

  /** 同时启动已就绪的机位；未加载的机位在就绪后追到当前位置。 */
  function play() {
    const master = leader();
    if (!master && !timelineOnly) {
      return;
    }
    setError("");
    if (position.current >= (master?.duration ?? duration) - 0.001) {
      seek(0);
    }
    running.current = true;
    setPlaying(true);
    for (const video of videos.current.values()) {
      if (video.currentTime < video.duration) {
        void video.play().catch((reason: unknown) => {
          if (reason instanceof DOMException && reason.name === "AbortError") {
            return;
          }
          if (running.current && video.isConnected) {
            setError("视频未能开始播放，请重试。");
            pause();
          }
        });
      }
    }
  }

  /** 播放时跟随主机位；暂停和拖动时保留用户指定的时刻。 */
  function update(video: HTMLVideoElement) {
    if (!running.current || video !== leader()) {
      return;
    }
    const next = Math.min(video.currentTime, duration);
    position.current = next;
    setTime(next);
    for (const follower of videos.current.values()) {
      const target = Math.min(next, follower.duration);
      if (
        follower !== video &&
        Math.abs(follower.currentTime - target) > driftTolerance
      ) {
        follower.currentTime = target;
      }
    }
    if (video.ended || next >= duration) {
      pause();
    }
  }

  /** 调整当前及后续加入的片段的倍速。 */
  function changeRate(next: number) {
    speed.current = next;
    setRate(next);
    for (const video of videos.current.values()) {
      video.playbackRate = next;
    }
  }

  return {
    time,
    rate,
    playing,
    ready: timelineOnly || ready > 0,
    error,
    attach,
    pause,
    seek,
    step,
    play,
    update,
    changeRate,
  };
}
