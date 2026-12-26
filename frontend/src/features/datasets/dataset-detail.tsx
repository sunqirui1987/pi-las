"use client";

import { useCallback, useState } from "react";
import {
  getDataset,
  getDatasetPreview,
  isReadableDataset,
} from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { formatLabel, sourceLabel, statusLabel } from "./dataset-metadata";
import { ReleasePanel } from "./release-panel";
import { DatasetPreviewPanel } from "./dataset-preview";
import { useResource } from "../shared/use-resource";
import { DatasetImportDialog } from "./dataset-import";

/** 显示登记和读取方式；云端预览失败不隐藏已有登记。 */
export function DatasetDetail({ id }: { id: string }) {
  const [binding, setBinding] = useState(false);
  const load = useCallback(
    (signal: AbortSignal) => getDataset(id, signal),
    [id],
  );
  const { value: item, loading, error, retry } = useResource(load);
  return (
    <>
      <PageHeading
        title={item?.display_name ?? item?.name ?? "数据集详情"}
        description={item && item.display_name ? item.name : undefined}
        back={{ href: "/datasets", label: "返回数据集" }}
        action={
          item?.source === "UNBOUND" && (
            <button
              type="button"
              className="primary"
              onClick={() => setBinding(true)}
            >
              绑定目录
            </button>
          )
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
      {item && (
        <>
          <section className="card dataset-summary">
            <h2>存储与读取</h2>
            <div className="dataset-facts">
              <span className="pill">{formatLabel(item.format)}</span>
              <span className="pill">
                {sourceLabel(item.source, item.published_result)}
              </span>
              {item.episodes !== undefined && (
                <span className="pill">{item.episodes} 条 Episode</span>
              )}
              <span className="pill">{statusLabel(item)}</span>
            </div>
            <p>
              {item.location
                ? item.location.bucket + " / " + item.location.prefix
                : "尚未绑定存储目录"}
            </p>
            <p className="muted">
              {item.source === "TARGET"
                ? "保存位置已预留，可在正式运行时选为保存目标。待写入数据集不能预览或用作工作流输入。"
                : item.source === "UNBOUND"
                  ? "绑定包含 meta、data 和 videos 的录制根目录后，即可预览并用作工作流输入。"
                  : "一条样本对应一个 Episode。轨迹和视频分片可能被多条 Episode 共享，运行前会固定索引与对象修订。"}
            </p>
          </section>
          {isReadableDataset(item) && <RegisteredPreview id={id} />}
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
          {!item.source && <ReleasePanel key={id} id={id} />}
        </>
      )}
    </>
  );
}

/** 单独读取目录样本，允许在暂时不可读后重试。 */
function RegisteredPreview({ id }: { id: string }) {
  const load = useCallback(
    (signal: AbortSignal) => getDatasetPreview(id, signal),
    [id],
  );
  const preview = useResource(load);
  if (preview.loading) return <Feedback kind="loading">正在读取样本…</Feedback>;
  if (preview.error)
    return (
      <Feedback
        kind="error"
        action={
          <button type="button" onClick={preview.retry}>
            重新读取样本
          </button>
        }
      >
        {preview.error}
      </Feedback>
    );
  return preview.value ? <DatasetPreviewPanel preview={preview.value} /> : null;
}
