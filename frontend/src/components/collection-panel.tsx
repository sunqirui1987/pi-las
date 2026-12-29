/** 集合页复用搜索控件，表格和卡片分别使用适合内容密度的标题区。 */
import { Search, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { PageHeading } from "./page-heading";

/** 为集合提供统一工具栏；筛选规则和渲染内容由业务模块决定。 */
export function CollectionPanel({
  title,
  icon: Icon,
  filters,
  children,
}: {
  title: string;
  icon: LucideIcon;
  filters?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="collection card">
      <div className="collection-toolbar">
        <h2>
          <Icon size={18} aria-hidden />
          {title}
        </h2>
        {filters && <div className="collection-filters">{filters}</div>}
      </div>
      {children}
    </section>
  );
}

/** 跨目录复用的受控搜索框；可访问名称独立于占位文本。 */
export function SearchField({
  label,
  placeholder,
  value,
  onChange,
}: {
  label: string;
  placeholder: string;
  value: string;
  /** 通知目录更新关键词。 */
  onChange: (value: string) => void;
}) {
  return (
    <label className="search-field">
      <Search size={16} aria-hidden />
      <input
        aria-label={label}
        type="search"
        placeholder={placeholder}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </label>
  );
}

/** 卡片目录使用单行页头和搜索框，结果与反馈由业务页提供。 */
export function CatalogPanel({
  title,
  search,
  children,
}: {
  title: string;
  search: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="catalog-panel">
      <PageHeading title={title} action={search} />
      {children}
    </section>
  );
}
