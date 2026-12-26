"use client";

import Link from "next/link";
import { Database, Plus, SearchX } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { listDatasets } from "../../adapters/datasets/datasets";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { DatasetImportDialog } from "./dataset-import";
import { formatLabel, sourceLabel, statusLabel } from "./dataset-metadata";
import { DatasetSettings, type DatasetAction } from "./dataset-settings";
import { useResource } from "../shared/use-resource";

/** 按名称筛选数据集登记，不为列表逐个访问云端。 */
export function DatasetList() {
  const [showTargets, setShowTargets] = useState(false);
  const [adding, setAdding] = useState(false);
  const [query, setQuery] = useState("");
  const [action, setAction] = useState<DatasetAction>();
  const [saved, setSaved] = useState(false);
  const addButton = useRef<HTMLButtonElement>(null);
  const load = useCallback(
    (signal: AbortSignal) => listDatasets(query, signal),
    [query],
  );
  const items = useResource(load);
  const filtered = Boolean(query.trim());
  const visible = items.value?.items.filter(
    (item) => (item.source === "TARGET") === showTargets,
  );
  const title = showTargets ? "保存目标" : "数据集列表";
  const addLabel = showTargets ? "创建保存目标" : "登记录制";

  // 刷新会移除旧行，保存后将键盘焦点交回稳定入口。
  useEffect(() => {
    if (!saved || action) return;
    addButton.current?.focus();
    setSaved(false);
  }, [action, saved]);

  /** 恢复完整登记列表，清除名称条件。 */
  function clearFilters() {
    setQuery("");
  }

  return (
    <>
      <PageHeading
        title="数据集"
        description={
          showTargets
            ? "管理供客户 API 和独立算子测试使用的显式目标。"
            : "登记已有 LeRobot V3 录制，查看工作流发布的数据集。"
        }
        action={
          <button
            ref={addButton}
            type="button"
            className="primary icon-button"
            aria-haspopup="dialog"
            onClick={() => setAdding(true)}
          >
            <Plus size={16} aria-hidden /> {addLabel}
          </button>
        }
      />
      {adding && (
        <DatasetImportDialog
          target={showTargets}
          onClose={() => setAdding(false)}
        />
      )}
      {action && (
        <DatasetSettings
          action={action}
          onClose={() => setAction(undefined)}
          onSaved={() => {
            items.retry();
            setSaved(true);
          }}
        />
      )}
      <CollectionPanel
        title={title}
        icon={Database}
        filters={
          <>
            <button
              type="button"
              onClick={() => {
                setShowTargets(!showTargets);
                clearFilters();
              }}
            >
              {showTargets ? "返回数据集" : "保存目标"}
            </button>
            <SearchField
              label="搜索数据集"
              placeholder="按中英文名称搜索"
              value={query}
              onChange={setQuery}
            />
          </>
        }
      >
        {items.loading && <Feedback kind="loading">正在读取数据集…</Feedback>}
        {items.error && (
          <Feedback
            kind="error"
            action={
              <button type="button" onClick={items.retry}>
                重试
              </button>
            }
          >
            {items.error}
          </Feedback>
        )}
        {visible?.length === 0 && (
          <EmptyState
            icon={filtered ? SearchX : Database}
            title={
              filtered
                ? "没有匹配的数据集"
                : showTargets
                  ? "还没有保存目标"
                  : "还没有数据集"
            }
            description={
              filtered
                ? undefined
                : showTargets
                  ? "可为客户 API 或独立算子测试创建目标。"
                  : "选择「登记录制」，从授权目录读取已有录制。"
            }
            action={
              filtered && (
                <button type="button" onClick={clearFilters}>
                  清空条件
                </button>
              )
            }
          />
        )}
        {visible && visible.length > 0 && (
          <div className="table-scroll">
            <table className="collection-table" aria-label={title}>
              <thead>
                <tr>
                  <th>名称</th>
                  <th>格式</th>
                  <th>来源</th>
                  <th>Episode 数</th>
                  <th>状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((item) => (
                  <tr key={item.dataset_id}>
                    <td>
                      <Link
                        href={
                          "/datasets/" + encodeURIComponent(item.dataset_id)
                        }
                      >
                        {item.display_name ?? item.name}
                      </Link>
                    </td>
                    <td>{formatLabel(item.format)}</td>
                    <td>{sourceLabel(item.source, item.published_result)}</td>
                    <td>{item.episodes ?? "—"}</td>
                    <td>
                      <span className="pill">{statusLabel(item)}</span>
                    </td>
                    <td>
                      <button
                        type="button"
                        aria-haspopup="dialog"
                        onClick={() => setAction({ kind: "edit", item })}
                      >
                        编辑
                      </button>
                      <button
                        type="button"
                        className="danger"
                        aria-haspopup="dialog"
                        onClick={() => setAction({ kind: "delete", item })}
                      >
                        删除
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
    </>
  );
}
