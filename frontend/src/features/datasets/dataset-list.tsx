"use client";

/** 工作台共享录制和结果的目录，数据状态来自当前登记类型。 */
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
import { sourceLabel, statusLabel } from "./dataset-metadata";
import { DatasetSettings, type DatasetAction } from "./dataset-settings";
import { useResource } from "../shared/use-resource";

/** 按名称筛选数据集登记，不为列表逐个访问云端。 */
export function DatasetList() {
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
  const visible = items.value?.items;
  const title = "数据集列表";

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
        description="管理 LeRobot V3 录制并查看工作流结果。"
        action={
          <button
            ref={addButton}
            type="button"
            className="primary icon-button"
            aria-haspopup="dialog"
            onClick={() => setAdding(true)}
          >
            <Plus size={16} aria-hidden /> 登记录制
          </button>
        }
      />
      {adding && <DatasetImportDialog onClose={() => setAdding(false)} />}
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
          <SearchField
            label="搜索数据集"
            placeholder="按中英文名称搜索"
            value={query}
            onChange={setQuery}
          />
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
            title={filtered ? "没有匹配的数据集" : "还没有数据集"}
            description={
              filtered
                ? undefined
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
                    <td>
                      {item.is_result ? "工作流结果" : sourceLabel(item.source)}
                    </td>
                    <td>{item.episodes ?? "—"}</td>
                    <td>
                      <span
                        className={
                          item.source === "UNBOUND"
                            ? "pill"
                            : "pill pill-active"
                        }
                      >
                        {statusLabel(item)}
                      </span>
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
