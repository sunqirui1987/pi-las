/** 使用 Episode 相对秒数定位播放和动作分段。 */
import type { TimelineEditor } from "./use-timeline-editor";
import { ScanLine, Pencil, Undo2, CloudUpload } from "lucide-react";
import type { CSSProperties } from "react";
import type { ActionSegment } from "../../adapters/datasets/datasets";
import { EpisodeActionTrack } from "./episode-action-track";
import { clock } from "./episode-time";

/** 时间轴接收以秒为单位的播放位置与录制时长。 */
type TimelineProps = {
  segments?: ActionSegment[];
  source?: string;
  editor?: TimelineEditor;
  changed?: boolean;
  /** 进入当前时间轴的独立编辑会话。 */
  onEdit?: () => void;
  /** 在跳转或结束编辑前暂停。 */
  onPause?: () => void;
  /** 只播放选中的动作。 */
  onTrial?: (start: number, end: number) => void;
  duration: number;
  fps: number;
  time: number;
  /** 将播放器定位到指定的 Episode 相对秒数。 */
  onSeek: (time: number) => void;
};

/** 在共用刻度下突出动作分段，定位作用于所有已加载的画面。 */
export function EpisodeTimeline({
  segments,
  source,
  editor,
  changed,
  onEdit,
  onPause,
  onTrial,
  duration,
  fps,
  time,
  onSeek,
}: TimelineProps) {
  const instructions =
    segments?.filter((segment) => segment.subtask?.trim()).length ?? 0;
  const ticks = [0, 0.25, 0.5, 0.75, 1];
  return (
    <section className="dataset-timeline" aria-label="录制时间轴">
      <header>
        <h3>
          <ScanLine size={16} aria-hidden />
          动作时间轴
          <span className="muted">
            {segments?.length ?? 0} 段 · {instructions} 段有子任务
          </span>
          {changed && <small className="draft-indicator">草稿 · 未保存</small>}
        </h3>
        {editor ? (
          <div className="review-row">
            <button
              type="button"
              disabled={editor.busy || !editor.canUndo}
              onClick={editor.undo}
            >
              <Undo2 size={14} aria-hidden />
              撤销
            </button>
            <button
              type="button"
              disabled={editor.busy}
              onClick={() => {
                onPause?.();
                editor.cancel();
              }}
            >
              取消
            </button>
            <button
              className="primary"
              type="button"
              disabled={editor.busy || !!editor.error || !editor.modified}
              onClick={() => {
                onPause?.();
                void editor.finish();
              }}
            >
              <CloudUpload size={15} aria-hidden />
              {editor.busy ? "正在保存…" : "保存到云端"}
            </button>
          </div>
        ) : (
          onEdit && (
            <button type="button" onClick={onEdit}>
              <Pencil size={14} aria-hidden />
              编辑
            </button>
          )
        )}
      </header>
      {source && (
        <p className="muted">
          {source}
          {!editor?.modified &&
            instructions === 0 &&
            onEdit &&
            "。当前没有子任务指令。需要自动生成时，请在工作流中将「动作时序标注」连接到输出。"}
        </p>
      )}
      {editor && (
        <div className="timeline-save-note" role="status">
          {editor.busy
            ? "正在写入七牛云并校验结果，请保留此页面。"
            : "保存到当前数据集，链接和已发布的训练版本保持不变。"}
        </div>
      )}
      {editor?.failure && <p role="alert">{editor.failure}</p>}
      <div
        inert={editor?.busy}
        className="dataset-timeline-body"
        style={
          {
            "--episode-progress": (100 * time) / duration + "%",
          } as CSSProperties
        }
      >
        <input
          type="range"
          aria-label="录制时间位置"
          aria-valuetext={clock(time, true)}
          min={0}
          max={duration}
          step={1 / fps}
          value={time}
          onChange={(event) => onSeek(event.currentTarget.valueAsNumber)}
        />
        <div className="dataset-ticks" aria-hidden>
          {ticks.map((fraction) => (
            <span key={fraction} style={{ left: fraction * 100 + "%" }}>
              {clock(duration * fraction, duration < 12)}
            </span>
          ))}
        </div>
        <EpisodeActionTrack
          segments={segments ?? []}
          duration={duration}
          time={time}
          fps={fps}
          editor={editor}
          onPause={onPause}
          onTrial={onTrial}
          onSeek={(at) => {
            onPause?.();
            onSeek(at);
          }}
        />
      </div>
    </section>
  );
}
