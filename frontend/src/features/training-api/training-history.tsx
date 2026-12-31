/** 发布记录按版本列出，调用和移除授权入口彼此独立。 */
import { useState } from "react";
import { useRouter } from "next/navigation";
import { Code2, History, Trash2 } from "lucide-react";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState, Feedback } from "../../components/feedback";
import { recordingTime } from "../../components/recording-time";
import { useTrainingHistory } from "./use-training";
import { templates, releaseURL, splitCounts } from "./training-examples";

/** 每条版本只占一行。名称、版本和模型可搜索，删除操作需要明确确认。 */
export function TrainingHistory() {
  const router = useRouter();
  const history = useTrainingHistory();
  const [query, setQuery] = useState("");
  const [deleting, setDeleting] = useState<{
    id: string;
    key: string;
    name: string;
  }>();
  const filter = query.trim().toLowerCase();
  const records = history.value?.filter((plan) =>
    [plan.name, plan.revision, templates[plan.template], plan.plan_id]
      .join(" ")
      .toLowerCase()
      .includes(filter),
  );
  return (
    <CollectionPanel
      title="我的发布版本"
      icon={History}
      filters={
        <SearchField
          label="搜索发布记录"
          placeholder="搜索名称、版本或模型"
          value={query}
          onChange={setQuery}
        />
      }
    >
      {history.error && (
        <Feedback
          kind="error"
          action={<button onClick={history.retry}>重试</button>}
        >
          {history.error}
        </Feedback>
      )}
      {history.loading && <Feedback kind="loading">正在读取发布记录…</Feedback>}
      {records?.length === 0 && (
        <EmptyState
          icon={History}
          title={filter ? "没有匹配的版本" : "还没有发布记录"}
          description={
            filter
              ? "换个关键词，或清空搜索查看全部记录。"
              : "发布训练数据后，就可以在这里调用固定版本。"
          }
          action={
            filter ? (
              <button onClick={() => setQuery("")}>清空搜索</button>
            ) : (
              <button onClick={() => router.push("/training-api")}>
                去发布
              </button>
            )
          }
        />
      )}
      {records && records.length > 0 && (
        <div className="release-list">
          <div className="release-row release-labels" aria-hidden>
            <span>数据集 / 版本</span>
            <span>接入方式</span>
            <span>训练 / 验证</span>
            <span>发布时间</span>
            <span>操作</span>
          </div>
          {records.map((plan) => {
            const id = plan.plan_id;
            if (!id) {
              return null;
            }
            const counts = splitCounts(plan);
            const name =
              plan.name || plan.sources[0]?.display_name || "历史发布";
            return (
              <article className="release-row" key={id} aria-label={name}>
                <div className="release-name">
                  <strong>{name}</strong>
                  <small>
                    {plan.revision.slice(0, 12)} · {plan.sources.length} 个来源
                  </small>
                </div>
                <span>{templates[plan.template] || "历史模板"}</span>
                <span
                  aria-label={
                    "训练 " +
                    counts.train +
                    " 条，验证 " +
                    counts.validation +
                    " 条"
                  }
                >
                  <span className="release-mobile-label">训练 / 验证　</span>
                  {counts.train} / {counts.validation}
                </span>
                <time dateTime={plan.created_at}>
                  {recordingTime(plan.created_at)}
                </time>
                <div className="release-actions">
                  <button onClick={() => router.push(releaseURL(id))}>
                    <Code2 size={15} />
                    {plan.version === 2 ? "调用数据集" : "版本详情"}
                  </button>
                  <button
                    className="icon-button release-delete"
                    aria-label="删除发布记录"
                    title="删除发布记录"
                    onClick={() =>
                      setDeleting({ id, key: crypto.randomUUID(), name })
                    }
                  >
                    <Trash2 size={16} />
                  </button>
                </div>
              </article>
            );
          })}
        </div>
      )}
      {deleting && (
        <ConfirmDialog
          title="删除这条发布记录？"
          description={
            "删除「" +
            deleting.name +
            "」后，训练机将无法继续拉取新分片，正在训练的任务可能中断。源数据集和已缓存的文件会保留。"
          }
          label="确认删除"
          onClose={() => setDeleting(undefined)}
          onConfirm={() => history.remove(deleting.id, deleting.key)}
        />
      )}
    </CollectionPanel>
  );
}
