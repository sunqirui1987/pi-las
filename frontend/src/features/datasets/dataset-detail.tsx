"use client";

import { useCallback, useState } from "react";
import {
  getDataset,
  isReadableDataset,
} from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { sourceLabel, statusLabel } from "./dataset-metadata";
import { DatasetBrowser } from "./dataset-preview";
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
            <header>
              <h2>存储与读取</h2>
              <span className="pill">{statusLabel(item)}</span>
            </header>
            <dl>
              <div>
                <dt>来源</dt>
                <dd>
                  {item.is_result ? "工作流结果" : sourceLabel(item.source)}
                </dd>
              </div>
              <div>
                <dt>格式</dt>
                <dd>LeRobot V3</dd>
              </div>
              <div>
                <dt>存储目录</dt>
                <dd>
                  {item.location
                    ? item.location.bucket + " / " + item.location.prefix
                    : "尚未绑定存储目录"}
                </dd>
              </div>
            </dl>
            {item.source === "UNBOUND" && (
              <p className="muted">
                绑定包含 meta、data 和 videos 的录制根目录后，即可预览。
              </p>
            )}
          </section>
          {isReadableDataset(item) && (
            <DatasetBrowser key={id} id={id} result={!!item.is_result} />
          )}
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
