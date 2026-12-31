/** 按真实时间回放选中的图像和传感器通道，显示每路最近一个已接收的样本。 */
import { useEffect, useRef, useState } from "react";
import { Activity, Camera, Pause, Play, Radio } from "lucide-react";
import type {
  RecordingIndex,
  RecordingStream,
} from "../../adapters/datasets/recording";
import type { Observation } from "../../adapters/datasets/ros-message";
import { ResourceFeedback } from "../../components/resource-feedback";
import {
  useRecordingFrame,
  useRecordingPlayback,
} from "./use-recording-playback";
import "./recording-player.css";

/** 原始图像按消息给出的尺寸逐帧写入，像素不离开浏览器。 */
function Pixels({
  frame,
}: {
  frame: Extract<Observation, { kind: "pixels" }>;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const context = ref.current?.getContext("2d");
    context?.putImageData(
      new ImageData(frame.rgba, frame.width, frame.height),
      0,
      0,
    );
  }, [frame]);
  return (
    <canvas
      ref={ref}
      width={frame.width}
      height={frame.height}
      role="img"
      aria-label="采集图像"
    />
  );
}

/** 图片载荷由适配器检查签名，浏览器无法解码时明确标出。 */
function CompressedFrame({ src }: { src: string }) {
  const [failed, setFailed] = useState("");
  if (failed === src) {
    return <p>无法读取这张压缩图像。</p>;
  }
  return <img src={src} alt="采集图像" onError={() => setFailed(src)} />;
}

/** 根据帧解码结果选择图像、数值表或单帧错误提示。 */
function FrameContent({ frame }: { frame: Observation }) {
  switch (frame.kind) {
    case "pixels":
      return (
        <>
          <Pixels frame={frame} />
          <small>
            {frame.width} × {frame.height} · {frame.format}
          </small>
        </>
      );
    case "compressed":
      return <CompressedFrame src={frame.src} />;
    case "info":
      return <p>{frame.message}</p>;
    case "values":
      if (!frame.rows.length) {
        return <p>该样本没有数值。</p>;
      }
      return (
        <dl>
          {frame.rows.map((row, i) => (
            <div key={i}>
              <dt>{row.name}</dt>
              <dd>{row.value}</dd>
            </div>
          ))}
        </dl>
      );
  }
}

/** 根据消息类型区分图像与传感器，话题名由现场决定。 */
function isCamera(stream: RecordingStream) {
  return (
    stream.message_type === "sensor_msgs/msg/Image" ||
    stream.message_type === "sensor_msgs/msg/CompressedImage"
  );
}

/** 每类只读取一个通道，选中其他话题时保持同一时间位置。 */
function ChannelView({
  id,
  streams,
  seconds,
}: {
  id: string;
  streams: RecordingStream[];
  seconds: number;
}) {
  const [key, select] = useState(streams[0].key);
  const channel = streams.find((stream) => stream.key === key) ?? streams[0];
  const { resource, frame, stamp } = useRecordingFrame(id, channel, seconds);
  const camera = isCamera(channel);
  const Icon = camera ? Camera : Activity;
  return (
    <section className="recording-channel">
      <header>
        <Icon size={16} aria-hidden />
        {streams.length > 1 ? (
          <select
            aria-label={camera ? "图像话题" : "数据通道"}
            value={key}
            onChange={(event) => select(event.target.value)}
          >
            {streams.map((s) => (
              <option key={s.key} value={s.key}>
                {s.topic || s.key}
              </option>
            ))}
          </select>
        ) : (
          <strong>{channel.topic || channel.key}</strong>
        )}
        {stamp !== undefined && <time>{stamp.toFixed(3)} s</time>}
      </header>
      <div className={camera ? "recording-picture" : "recording-values"}>
        <ResourceFeedback {...resource} />
        {frame && <FrameContent frame={frame} />}
        {!resource.loading && !resource.error && !frame && (
          <p>尚未到达首条消息</p>
        )}
      </div>
    </section>
  );
}

/** 保留所有话题的实际样本量；标称频率不能当作接收速率。 */
export function RecordingPlayer({
  id,
  index,
}: {
  id: string;
  index: RecordingIndex;
}) {
  const cameras = index.streams.filter(isCamera);
  const sensors = index.streams.filter((s) => !isCamera(s));
  const { seconds, duration, playing, toggle, scrub } =
    useRecordingPlayback(index);
  return (
    <section className="card recording-player" aria-label="录制回放">
      <header className="recording-title">
        <h2>
          <Radio size={18} aria-hidden />
          录制回放
        </h2>
        <span>
          {index.streams.length} 个通道 ·{" "}
          {index.streams
            .reduce((n, s) => n + s.samples, 0)
            .toLocaleString("zh-CN")}{" "}
          条样本
        </span>
      </header>
      <div className="recording-channels">
        {[cameras, sensors].map(
          (group, i) =>
            group.length > 0 && (
              <ChannelView key={i} id={id} streams={group} seconds={seconds} />
            ),
        )}
      </div>
      <div className="recording-controls">
        <button
          type="button"
          className="icon-button"
          aria-label={playing ? "暂停" : "播放"}
          onClick={toggle}
        >
          {playing ? (
            <Pause size={16} aria-hidden />
          ) : (
            <Play size={16} aria-hidden />
          )}
        </button>
        <input
          type="range"
          min={0}
          max={duration}
          step="any"
          aria-label="回放位置"
          aria-valuetext={seconds.toFixed(3) + " 秒"}
          value={seconds}
          onChange={(event) => scrub(Number(event.target.value))}
        />
        <span>
          {seconds.toFixed(2)} / {duration.toFixed(2)} 秒
        </span>
      </div>
      <div className="recording-table">
        <table aria-label="通道信息">
          <thead>
            <tr>
              <th>话题 / 通道</th>
              <th>消息类型</th>
              <th>输入编码</th>
              <th>标称频率</th>
              <th>样本数</th>
            </tr>
          </thead>
          <tbody>
            {index.streams.map((stream) => (
              <tr key={stream.key}>
                <td>{stream.topic || stream.key}</td>
                <td>
                  {stream.message_type ||
                    stream.fields
                      ?.map((f) => f.name + " · " + f.dtype)
                      .join("、")}
                </td>
                <td>{stream.encoding.toUpperCase()}</td>
                <td>{stream.hz} Hz</td>
                <td>{stream.samples}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
