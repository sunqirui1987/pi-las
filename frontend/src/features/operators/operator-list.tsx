/** 展示工作台已登记的算子，不在广场提交任务。 */
"use client";

import {
  ArrowUpRight,
  BookOpen,
  Boxes,
  LockKeyhole,
  SearchX,
} from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import {
  operatorPath,
  type OperatorSummary,
} from "../../adapters/operators/catalog";
import { CatalogPanel, SearchField } from "../../components/collection-panel";
import { EmptyState } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import { OperatorMark } from "./operator-mark";
import { connectionName, OperatorSetup } from "./operator-setup";
import { useCatalog } from "./use-catalog";

/** 卡片的 API 接入与在线测试均指向当前算子。 */
function OperatorCard({ item }: { item: OperatorSummary }) {
  const href = operatorPath(item.operator_id);
  const missing = item.missing_connection;
  return (
    <article className="operator-card" data-blocked={Boolean(missing)}>
      <div className="operator-card-top">
        <OperatorMark icon={item.icon} />
        <span className="operator-tag">
          {item.category} ·{" "}
          {item.supports_workflow ? "支持工作流" : "仅独立调用"}
        </span>
      </div>
      <h3>
        <Link href={href}>
          {item.name} <ArrowUpRight size={16} aria-hidden />
        </Link>
      </h3>
      <code className="operator-id">{item.operator_id}</code>
      <p>{item.description}</p>
      <div className="operator-card-links">
        <Link
          className="operator-card-api"
          href={href}
          aria-label={item.name + " API 接入"}
        >
          API 接入 <ArrowUpRight size={14} aria-hidden />
        </Link>
        {missing ? (
          <button
            type="button"
            disabled
            className="operator-test-blocked"
            aria-label={
              item.name + " 在线测试，" + connectionName(missing) + "未配置"
            }
          >
            <LockKeyhole size={13} aria-hidden /> {connectionName(missing)}
            未配置
          </button>
        ) : (
          <Link
            className="operator-card-api"
            href={href + "?view=test"}
            aria-label={item.name + " 在线测试"}
          >
            在线测试 <ArrowUpRight size={14} aria-hidden />
          </Link>
        )}
      </div>
    </article>
  );
}

/** 分类数量按已登记算子统计；筛选同时匹配分类与关键字。 */
export function OperatorList() {
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("");
  const catalog = useCatalog();
  const term = query.trim().toLowerCase();
  const total = catalog.items.length;
  const counts = new Map<string, number>();
  for (const item of catalog.items) {
    counts.set(item.category, (counts.get(item.category) ?? 0) + 1);
  }
  if (kind && !counts.has(kind)) {
    counts.set(kind, 0);
  }
  const results = catalog.items.filter((item) => {
    const matchesKind = !kind || kind === item.category;
    const matchesTerm = [item.name, item.operator_id, item.description].some(
      (value) => value.toLowerCase().includes(term),
    );
    return matchesKind && matchesTerm;
  });
  const filtered = Boolean(term || kind);
  const catalogReady = !catalog.loading && !catalog.error;
  const filters = [["", total] as const, ...counts.entries()];

  /** 清除当前搜索和分类。 */
  function clearFilters() {
    setQuery("");
    setKind("");
  }

  return (
    <div className="operator-market">
      <CatalogPanel
        title="算子广场"
        search={
          <div className="operator-market-actions">
            <SearchField
              label="搜索算子"
              placeholder="搜索名称、ID 或说明"
              value={query}
              onChange={setQuery}
            />
            <Link href="/operators/docs/development">
              <BookOpen size={16} aria-hidden />
              算子开发文档
            </Link>
          </div>
        }
      >
        <ResourceFeedback {...catalog} />
        {catalogReady && (
          <>
            <OperatorSetup items={catalog.items} refresh={catalog.refresh} />
            <div className="operator-market-toolbar">
              <div
                className="operator-market-filters"
                role="group"
                aria-label="算子分类"
              >
                {filters.map(([category, count]) => (
                  <button
                    key={category}
                    type="button"
                    aria-pressed={kind === category}
                    onClick={() => setKind(category)}
                  >
                    {category || "全部分类"} <span>{count}</span>
                  </button>
                ))}
              </div>
              <div className="operator-list-summary">
                <p role="status">
                  {filtered
                    ? `找到 ${results.length} 个算子，共 ${total} 个算子`
                    : `共 ${total} 个算子`}
                </p>
                {filtered && (
                  <button type="button" onClick={clearFilters}>
                    清空条件
                  </button>
                )}
              </div>
            </div>
            {results.length === 0 ? (
              <EmptyState
                icon={filtered ? SearchX : Boxes}
                title={filtered ? "没有匹配的算子" : "暂无已登记算子"}
                description={
                  filtered
                    ? "试试其他关键词，或清空条件查看全部算子。"
                    : "开发人员可查看算子开发文档，按步骤发布并登记算子。"
                }
              />
            ) : (
              <div className="operator-grid" aria-label="算子列表">
                {results.map((item) => (
                  <OperatorCard
                    key={operatorPath(item.operator_id)}
                    item={item}
                  />
                ))}
              </div>
            )}
          </>
        )}
      </CatalogPanel>
    </div>
  );
}
