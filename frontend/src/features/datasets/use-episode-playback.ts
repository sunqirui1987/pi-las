/** 用 Episode 相对秒控制机位、时间轴和轨迹，只有操作视频元素时才换算分片偏移。 */
import { useCallback, useEffect, useRef, useState } from "react";
import type { EpisodeCamera } from "../../adapters/datasets/datasets";

/** 两个片段的画面有明显漂移时才重新定位，避免持续触发解码。 */
const driftTolerance = 0.15;

/** 各机位的分片起点和可播放时长可以不同，单位为秒。 */
type Track = {
  derived: boolean;
  video: HTMLVideoElement;
  start: number;
  length: number;
};

/** 将源分片时钟限制在当前 Episode 内。 */
function relativeTime(track: Track) {
  return Math.max(
    0,
    Math.min(track.video.currentTime - track.start, track.length),
  );
}

/** 共享 MP4 的右边界属于下一条录制，定位片尾时保留最后一帧。 */
function positionTrack(track: Track, seconds: number, fps: number) {
  const { video, start, length } = track;
  let offset = Math.min(seconds, length);
  if (seconds >= length) {
    video.pause();
    if (start + length < video.duration) {
      offset = Math.max(0, length - 1 / fps);
    }
  }
  video.currentTime = start + offset;
}

/** 绑定一组无原生控件的视频，用最长的可播片段作为播放时钟。 */
export function useEpisodePlayback(
  duration: number,
  fps: number,
  timelineOnly = false,
  initialTime = 0,
) {
  const tracks = useRef(new Map<string, Track>());
  // 续签会改变注册顺序，同长度的机位仍以初始机位为主时钟。
  const primary = useRef<string | undefined>(undefined);
  const position = useRef(initialTime);
  const speed = useRef(1);
  const trialEnd = useRef<number | undefined>(undefined);
  const running = useRef(false);
  const [time, setTime] = useState(initialTime);
  const [rate, setRate] = useState(1);
  const [playing, setPlaying] = useState(false);
  const [ready, setReady] = useState(0);
  const [error, setError] = useState("");

  /** 暂停所有机位，保留当前位置供切换机位和续签。 */
  const pause = useCallback(() => {
    trialEnd.current = undefined;
    running.current = false;
    setPlaying(false);
    for (const { video } of tracks.current.values()) {
      video.pause();
    }
  }, []);

  /** 选择当前 Episode 中可播放范围最长的机位，忽略整个 MP4 的长度。 */
  function leader() {
    let master = primary.current
      ? tracks.current.get(primary.current)
      : undefined;
    for (const track of tracks.current.values()) {
      if (
        !master ||
        (master.derived && !track.derived) ||
        (master.derived === track.derived && track.length > master.length)
      ) {
        master = track;
      }
    }
    return master;
  }

  /** 试播到右侧边界时停在区间内最后一帧，防止跳到下一动作。 */
  const stopTrial = useCallback(
    (at: number) => {
      const end = trialEnd.current;
      if (end === undefined || at < end) {
        return false;
      }
      pause();
      const target = Math.max(0, (Math.ceil(end * fps - 1e-8) - 1) / fps);
      position.current = target;
      setTime(target);
      for (const track of tracks.current.values()) {
        positionTrack(track, target, fps);
      }
      return true;
    },
    [fps, pause],
  );
  /** 同步相对时钟并检查所有机位的右边界，短机位不得继续播放下一条。 */
  const sync = useCallback(
    (master: Track, alignFollowers: boolean) => {
      const next = relativeTime(master);
      if (stopTrial(next)) {
        return;
      }
      position.current = next;
      setTime(next);
      const finished = master.video.ended || next >= master.length - 1e-6;
      for (const track of tracks.current.values()) {
        const elapsed = relativeTime(track);
        if (
          elapsed >= track.length - 1e-6 ||
          (finished && next >= track.length)
        ) {
          if (
            elapsed < track.length ||
            !track.video.paused ||
            track.start + track.length < track.video.duration
          ) {
            positionTrack(track, track.length, fps);
          }
        } else if (
          alignFollowers &&
          track !== master &&
          Math.abs(elapsed - next) > driftTolerance
        ) {
          positionTrack(track, next, fps);
        }
      }
      if (finished) {
        pause();
      }
    },
    [fps, pause, stopTrial],
  );

  // timeupdate 不够频繁，按采样率补充边界检查。纯轨迹录制使用单调时钟。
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
        if (!timelineOnly) {
          const master = leader();
          if (master) {
            sync(master, false);
          }
          return;
        }
        const now = performance.now();
        const elapsed = (now - previous) / 1000;
        previous = now;
        position.current = Math.min(
          duration,
          position.current + elapsed * speed.current,
        );
        if (stopTrial(position.current)) {
          return;
        }
        setTime(position.current);
        if (position.current >= duration) {
          pause();
        }
      },
      1000 / Math.min(60, Math.max(fps, 20)),
    );
    return () => window.clearInterval(timer);
  }, [duration, fps, pause, playing, timelineOnly, sync, stopTrial]);

  /** 视频换源或重新加入后，恢复当前偏移、倍速和播放状态。 */
  const attach = useCallback(
    (camera: EpisodeCamera, video: HTMLVideoElement, derived = false) => {
      const key = (derived ? "depth:" : "camera:") + camera.camera_key;

      /** 只使用源文件与本条索引时间窗的交集。 */
      function align() {
        const start = camera.from_seconds;
        const length = Math.min(
          duration,
          Math.min(video.duration, camera.to_seconds) - start,
        );
        if (!Number.isFinite(length) || length <= 0) {
          setError("视频时长与录制索引不符，请刷新录制列表。");
          return;
        }
        const track = { video, start, length, derived };
        positionTrack(track, position.current, fps);
        video.playbackRate = speed.current;
        primary.current ??= key;
        tracks.current.set(key, track);
        setReady(tracks.current.size);
        if (running.current && position.current < length) {
          void video.play().catch(() => {
            if (tracks.current.get(key) === track && running.current) {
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
        if (tracks.current.get(key)?.video === video) {
          tracks.current.delete(key);
          setReady(tracks.current.size);
          // 续签只替换同一元素的地址，保留播放意图直到新地址的元数据就绪。
          if (!tracks.current.size && running.current && !video.isConnected) {
            pause();
          }
        }
      };
    },
    [duration, fps, pause],
  );

  /** 启动机位，忽略切换地址和主动暂停引起的中断。 */
  function startTrack(track: Track) {
    const video = track.video;
    void video.play().catch((reason: unknown) => {
      if (reason instanceof DOMException && reason.name === "AbortError") {
        return;
      }
      if (running.current && video.isConnected && !video.error) {
        setError("视频未能开始播放，请重试。");
        pause();
      }
    });
  }

  /** 将滑杆目标限制在 Episode 内，每个机位各自停在片尾。 */
  function seek(seconds: number) {
    const target = Math.max(0, Math.min(seconds, duration));
    position.current = target;
    setTime(target);
    for (const track of tracks.current.values()) {
      positionTrack(track, target, fps);
      if (running.current && target < track.length && track.video.paused) {
        startTrack(track);
      }
    }
    if (target >= (leader()?.length ?? duration)) {
      pause();
    }
  }

  /** 逐帧定位以录制帧率为单位，先暂停以便检查当前画面。 */
  function step(delta: number) {
    pause();
    const last = Math.round(duration * fps) - 1;
    const current = Math.min(last, Math.floor(position.current * fps + 1e-6));
    seek(Math.min(last, current + delta) / fps);
  }

  /** 同时启动已就绪的机位，片尾重播回到各自的分片起点。 */
  function play() {
    const master = leader();
    if (!master && !timelineOnly) {
      return;
    }
    setError("");
    if (position.current >= (master?.length ?? duration) - 0.001) {
      seek(0);
    }
    running.current = true;
    setPlaying(true);
    for (const track of tracks.current.values()) {
      if (position.current < track.length) {
        startTrack(track);
      }
    }
  }

  /** 从选段起点开始只播放当前片段。 */
  function trial(start: number, end: number) {
    pause();
    seek(start);
    trialEnd.current = end;
    play();
  }

  /** 浏览器报告进度或片尾时校正漂移，暂停时不覆盖用户指定的位置。 */
  function update(video: HTMLVideoElement) {
    const master = leader();
    if (running.current && master?.video === video) {
      sync(master, true);
    }
  }

  /** 调整当前及后续加入的片段的倍速。 */
  function changeRate(next: number) {
    speed.current = next;
    setRate(next);
    for (const { video } of tracks.current.values()) {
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
    trial,
    update,
    changeRate,
  };
}
