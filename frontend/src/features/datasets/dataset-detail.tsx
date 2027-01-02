"use client";

/** 数据集详情优先呈现样本预览，保留绑定入口和当前存储摘要。 */
import { useCallback, useState } from "react";
import {
  CalendarDays,
  Cpu,
  Database,
  FileCode2,
  Folder,
  Timer,
} from "lucide-react";
import "./dataset-detail.css";
import { type Dataset, getDataset } from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import {
  recordingTime,
  recordingDuration,
} from "../../components/recording-time";
import { PageHeading } from "../../components/page-heading";
import { useConversion } from "./use-conversion";
import { formatLabel, sourceLabel, statusLabel } from "./dataset-metadata";
import { SampleBrowser } from "./sample-browser";
import { DatasetBrowser } from "./dataset-preview";
import { useResource } from "../shared/use-resource";
import { DatasetImportDialog } from "./dataset-import";

/** 概览只展示登记时已知的信息，样本读取由下方播放器负责。 */
function RecordingOverview({ item }: { item: Dataset }) {
  return (
    <section
      className="card recording-overview"
      aria-labelledby="recording-overview-title"
    >
      <header>
        <h2 id="recording-overview-title">
          <Database size={18} aria-hidden />
          录制信息
        </h2>
        <span className="pill">{sourceLabel(item.source)}</span>
      </header>
      <dl className="recording-facts">
        <div>
          <dt>
            <FileCode2 size={15} aria-hidden />
            数据格式
          </dt>
          <dd>{formatLabel(item.format)}</dd>
        </div>
        <div>
          <dt>
            <Cpu size={15} aria-hidden />
            采集设备
          </dt>
          <dd>{item.device || "未提供"}</dd>
        </div>
        <div>
          <dt>
            <CalendarDays size={15} aria-hidden />
            录制时间
          </dt>
          <dd>{recordingTime(item.recorded_at)}</dd>
        </div>
        <div>
          <dt>
            <Timer size={15} aria-hidden />
            录制时长
          </dt>
          <dd>{recordingDuration(item.duration_ns) || "未提供"}</dd>
        </div>
      </dl>
      {item.location && (
        <div className="recording-location">
          <span>
            <Folder size={15} aria-hidden />
            存储目录
          </span>
          <code>
            {item.location.bucket} / {item.location.prefix}
          </code>
        </div>
      )}
    </section>
  );
}

/** 显示登记和读取方式；云端预览失败不隐藏已有登记。 */
export function DatasetDetail({ id }: { id: string }) {
  const [binding, setBinding] = useState(false);
  const load = useCallback(
    (signal: AbortSignal) => getDataset(id, signal),
    [id],
  );
  const { value: item, loading, error, retry, refresh } = useResource(load);
  const conversion = useConversion(item, refresh);
  if (item?.preview_kind === "episodes") {
    return <DatasetBrowser key={id} id={id} item={item} onRefresh={refresh} />;
  }
  return (
    <>
      <PageHeading
        title={item?.display_name ?? item?.name ?? "数据集详情"}
        description={item && item.display_name ? item.name : undefined}
        back={{ href: "/datasets", label: "返回数据集" }}
        action={
          <>
            {item?.source === "UNBOUND" && (
              <button
                type="button"
                className="primary"
                onClick={() => setBinding(true)}
              >
                绑定目录
              </button>
            )}
          </>
        }
      />
      {loading && <Feedback kind="loading">正在读取数据集…</Feedback>}
      {error && (
        <Feedback
          kind="error"
          action={
            <button type="button" onClick={retry}>
              重试
            </button>
          }
        >
          {error}
        </Feedback>
      )}
      {item && item.source !== "UNBOUND" && (
        <>
          <RecordingOverview item={item} />
          {item.conversion && (
            <section className="card recording-overview" aria-live="polite">
              <h2>
                {statusLabel(item)} ·{" "}
                {formatLabel(item.conversion.input_format)} → LeRobot V3
              </h2>
              {item.conversion.state === "FAILED" ? (
                <>
                  <p>{item.conversion.failure}</p>
                  <p className="muted">
                    原件有更新时请重新登记目录。若只是临时故障，可重试本次转换。
                  </p>
                  <button
                    type="button"
                    disabled={conversion.busy}
                    onClick={() => void conversion.retry()}
                  >
                    重试转换
                  </button>
                  {conversion.error && (
                    <Feedback kind="error">{conversion.error}</Feedback>
                  )}
                </>
              ) : (
                <p>完成后将自动显示 Episode 和可用轨迹。</p>
              )}
            </section>
          )}
          <SampleBrowser id={id} key={id} />
        </>
      )}
      {item?.source === "UNBOUND" && (
        <>
          <p className="muted">待绑定 · 请选择云端录制根目录。</p>
          {binding && item.source === "UNBOUND" && (
            <DatasetImportDialog
              binding={item}
              onClose={() => setBinding(false)}
              onBound={() => {
                setBinding(false);
                retry();
              }}
            />
          )}
        </>
      )}
    </>
  );
}
