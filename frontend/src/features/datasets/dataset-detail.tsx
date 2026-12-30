"use client";

/** 数据集详情优先呈现样本预览，保留绑定入口和当前存储摘要。 */
import { useCallback, useState } from "react";
import {
  getDataset,
  isReadableDataset,
} from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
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
  if (item && isReadableDataset(item)) {
    return <DatasetBrowser key={id} id={id} item={item} />;
  }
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
          <p className="muted">
            待绑定 · 绑定包含 meta、data 和 videos 的 LeRobot V3
            录制根目录后，即可预览。
          </p>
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
