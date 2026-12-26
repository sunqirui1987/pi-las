/** 广场只浏览已授权的算子，不在列表中调用服务。 */
"use client";

import { ArrowUpRight, Boxes, SearchX } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import {
  operatorVersionPath,
  type Operator,
} from "../../adapters/operators/catalog";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { OperatorMark } from "./operator-mark";
import { operatorKindLabel } from "./port-labels";
import { useCatalog } from "./use-catalog";

/** 卡片链接指向当前登记版本，刷新详情时仍读取同一版本。 */
function OperatorCard({ item }: { item: Operator }) {
  return (
    <li>
      <Link
        className="plaza-card"
        href={operatorVersionPath(item.operator_id, item.version)}
        aria-label={item.name + "，版本 " + item.version}
      >
        <div className="plaza-card-top">
          <OperatorMark item={item} />
          <ArrowUpRight size={17} aria-hidden />
        </div>
        <h3>{item.name}</h3>
        <code>{item.operator_id}</code>
        <p>{item.description || "暂无公开说明。"}</p>
        <div className="plaza-tags">
          <span>{operatorKindLabel(item)}</span>
          {item.availability === "UNAVAILABLE" && <span>未开放执行</span>}
          <span className="plaza-version">版本 {item.version}</span>
        </div>
      </Link>
    </li>
  );
}

/** 在平台目录按公开分类与名称等字段筛选。 */
export function OperatorGallery() {
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("");
  const catalog = useCatalog("gallery");
  const term = query.trim().toLowerCase();
  const kinds = Array.from(new Set(catalog.items.map(operatorKindLabel)));
  const results = catalog.items.filter((item) => {
    const matchesKind = !kind || kind === operatorKindLabel(item);
    const matchesTerm = [item.name, item.operator_id, item.description].some(
      (value) => value.toLowerCase().includes(term),
    );
    return matchesKind && matchesTerm;
  });
  const filtered = Boolean(term || kind);

  /** 清除当前检索条件。 */
  function clearFilters() {
    setQuery("");
    setKind("");
  }

  return (
    <>
      <PageHeading
        title="算子广场"
        description="查看平台登记的算子、版本及输入输出契约。"
      />
      <CollectionPanel
        title="全部算子"
        icon={Boxes}
        filters={
          <SearchField
            label="搜索算子"
            placeholder="搜索名称、标识或说明"
            value={query}
            onChange={setQuery}
          />
        }
      >
        {kinds.length > 1 && (
          <div className="plaza-filters" role="group" aria-label="算子分类">
            <button
              type="button"
              aria-pressed={kind === ""}
              onClick={() => setKind("")}
            >
              全部类型
            </button>
            {kinds.map((value) => (
              <button
                key={value}
                type="button"
                aria-pressed={kind === value}
                onClick={() => setKind(value)}
              >
                {value}
              </button>
            ))}
          </div>
        )}
        <ResourceFeedback {...catalog} />
        {!catalog.loading && !catalog.error && results.length === 0 && (
          <EmptyState
            icon={filtered ? SearchX : Boxes}
            title={filtered ? "没有匹配的算子" : "暂无登记算子"}
            description={
              filtered ? undefined : "平台管理员登记算子后，可在这里查看版本。"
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
        {results.length > 0 && (
          <ul className="plaza-grid" aria-label="算子列表">
            {results.map((item) => (
              <OperatorCard
                key={operatorVersionPath(item.operator_id, item.version)}
                item={item}
              />
            ))}
          </ul>
        )}
      </CollectionPanel>
    </>
  );
}
