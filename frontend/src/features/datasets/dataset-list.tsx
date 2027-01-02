"use client";

/** 工作台共享录制和结果的目录，数据状态来自当前登记类型。 */
import Link from "next/link";
import {
  ArrowDown,
  Database,
  Plus,
  SearchX,
  FolderOpen,
  Workflow,
  FolderClock,
  Pencil,
  Trash2,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { type Dataset } from "../../adapters/datasets/datasets";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import {
  recordingTime,
  recordingDuration,
} from "../../components/recording-time";
import { PageHeading } from "../../components/page-heading";
import { DatasetBatches } from "./dataset-batches";
import { DatasetImportDialog } from "./dataset-import";
import { formatLabel, sourceLabel, statusLabel } from "./dataset-metadata";
import { DatasetSettings, type DatasetAction } from "./dataset-settings";
import { useCatalog } from "./use-catalog";
import "./dataset-list.css";

const views = {
  all: "全部",
  recording: "录制",
  result: "工作流结果",
  unbound: "待绑定",
} as const;

/** 每个登记只计入一个分组，工作流结果优先于底层录制来源。 */
function category(item: Dataset) {
  if (item.is_result) {
    return "result";
  }
  return item.source === "UNBOUND" ? "unbound" : "recording";
}

/** 名称下优先展示内部名称，其余记录展示存储位置。 */
function DatasetName({ item }: { item: Dataset }) {
  const Icon = {
    result: Workflow,
    recording: FolderOpen,
    unbound: FolderClock,
  }[category(item)];
  const location =
    item.location && item.location.bucket + " / " + item.location.prefix;
  const detail = item.display_name ? item.name : location;
  return (
    <div className="dataset-name">
      <span className="feature-icon">
        <Icon size={18} aria-hidden />
      </span>
      <div>
        <Link href={"/datasets/" + encodeURIComponent(item.dataset_id)}>
          {item.display_name ?? item.name}
        </Link>
        {detail && <small title={detail}>{detail}</small>}
      </div>
    </div>
  );
}

/** 按名称筛选数据集登记，不为列表逐个访问云端。 */
export function DatasetList() {
  const [batching, setBatching] = useState(false);
  const [adding, setAdding] = useState(false);
  const [view, setView] = useState<keyof typeof views>("all");
  const [binding, setBinding] = useState<Dataset>();
  const items = useCatalog();
  const query = items.query;
  const [action, setAction] = useState<DatasetAction>();
  const [saved, setSaved] = useState(false);
  const addButton = useRef<HTMLButtonElement>(null);
  const filtered = Boolean(query.trim()) || view !== "all";
  const rows = items.value?.items;
  const complete = items.kind === "all" && !items.more && items.page === 1;
  const visible = rows?.filter(
    (item) => view === "all" || category(item) === view,
  );
  const counts = {
    all: rows?.length ?? 0,
    recording: 0,
    result: 0,
    unbound: 0,
  };
  rows?.forEach((item) => {
    counts[category(item)]++;
  });
  const title = "数据集列表";

  // 刷新会移除旧行，保存后将键盘焦点交回稳定入口。
  useEffect(() => {
    if (!saved || action) {
      return;
    }
    addButton.current?.focus();
    setSaved(false);
  }, [action, saved]);

  /** 恢复完整登记列表，清除名称条件。 */
  function clearFilters() {
    items.filter("", "all");
    setView("all");
  }

  return (
    <>
      <PageHeading
        title="数据集"
        description="管理设备采集、云端原始录制和工作流结果。"
        action={
          <button
            ref={addButton}
            type="button"
            className="primary icon-button"
            aria-haspopup="dialog"
            onClick={() => setAdding(true)}
          >
            <Plus size={16} aria-hidden /> 新建数据集
          </button>
        }
      />
      {batching && (
        <DatasetBatches
          onClose={() => {
            setBatching(false);
            items.refresh();
          }}
        />
      )}
      {adding && (
        <DatasetImportDialog
          onClose={() => setAdding(false)}
          onBatch={() => {
            setAdding(false);
            setBatching(true);
          }}
        />
      )}
      {binding && (
        <DatasetImportDialog
          binding={binding}
          onClose={() => setBinding(undefined)}
          onBound={() => {
            setBinding(undefined);
            items.retry();
            setSaved(true);
          }}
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
          <SearchField
            label="搜索数据集"
            placeholder="按中英文名称搜索"
            value={query}
            onChange={(text) => items.filter(text, view)}
          />
        }
      >
        <div className="dataset-views" role="group" aria-label="筛选数据集">
          {(Object.keys(views) as (keyof typeof views)[]).map((key) => (
            <button
              type="button"
              key={key}
              aria-pressed={view === key}
              onClick={() => {
                setView(key);
                if (!complete) {
                  items.filter(query, key);
                }
              }}
            >
              {views[key]} {complete && rows && <span>{counts[key]}</span>}
            </button>
          ))}
        </div>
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
                : "选择「新建数据集」导入云端录制，或前往「数据采集」接入设备。"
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
            <table
              className="collection-table dataset-table"
              aria-label={title}
            >
              <thead>
                <tr>
                  <th>名称</th>
                  <th aria-sort="descending">
                    创建时间 <ArrowDown size={14} aria-hidden />
                  </th>
                  <th>来源 / 格式</th>
                  <th>采集设备</th>
                  <th>录制时间</th>
                  <th>Episode 数</th>
                  <th>状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((item) => (
                  <tr key={item.dataset_id} data-kind={category(item)}>
                    <td>
                      <DatasetName item={item} />
                    </td>
                    <td className="dataset-created">
                      {item.created_at ? (
                        <time dateTime={item.created_at}>
                          {recordingTime(item.created_at)}
                        </time>
                      ) : (
                        <span className="muted">未记录</span>
                      )}
                    </td>
                    <td className="dataset-source">
                      {item.is_result ? "工作流结果" : sourceLabel(item.source)}
                      {item.source !== "UNBOUND" && (
                        <div className="muted">{formatLabel(item.format)}</div>
                      )}
                    </td>
                    <td className="dataset-device">
                      <span>{item.device || "未提供"}</span>
                    </td>
                    <td className="dataset-time">
                      {recordingTime(item.recorded_at)}
                      {item.duration_ns && (
                        <div className="muted">
                          {recordingDuration(item.duration_ns)}
                        </div>
                      )}
                    </td>
                    <td className="dataset-count">{item.episodes ?? "—"}</td>
                    <td>
                      <span
                        className={
                          item.source === "UNBOUND" ||
                          item.preview_kind === "containers"
                            ? "pill"
                            : "pill pill-active"
                        }
                      >
                        {statusLabel(item)}
                      </span>
                    </td>
                    <td>
                      <div className="dataset-actions">
                        {item.source === "UNBOUND" && (
                          <button
                            type="button"
                            aria-haspopup="dialog"
                            onClick={() => setBinding(item)}
                          >
                            绑定目录
                          </button>
                        )}
                        <button
                          type="button"
                          aria-haspopup="dialog"
                          onClick={() => setAction({ kind: "edit", item })}
                        >
                          <Pencil size={14} aria-hidden />
                          设置
                        </button>
                        <button
                          type="button"
                          className="danger"
                          aria-haspopup="dialog"
                          onClick={() => setAction({ kind: "delete", item })}
                        >
                          <Trash2 size={14} aria-hidden />
                          删除
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {(items.page > 1 || items.more) && (
          <div className="dataset-views">
            <button
              type="button"
              disabled={items.page === 1}
              onClick={items.previous}
            >
              上一页
            </button>
            <span>第 {items.page} 页</span>
            <button type="button" disabled={!items.more} onClick={items.next}>
              下一页
            </button>
          </div>
        )}
      </CollectionPanel>
    </>
  );
}
