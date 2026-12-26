"use client";

import { ArrowUp, FileText, Sparkles, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { useCanvasAssistant } from "./use-canvas-assistant";

/** 面板展示本地对话和候选，草稿写入仍由编辑器处理。 */
export function CanvasAssistant({
  assistant,
  open,
  revision,
  selection,
  draftReady,
  onApply,
  onClose,
}: {
  assistant: ReturnType<typeof useCanvasAssistant>;
  open: boolean;
  revision: number;
  selection?: { id: string; title: string };
  draftReady: boolean;
  onApply: (candidate: string, revision: number) => Promise<void>;
  onClose: () => void;
}) {
  const [text, setText] = useState("");
  const [excluded, setExcluded] = useState<string>();
  const reference = selection?.id === excluded ? undefined : selection;
  const messages = useRef<HTMLDivElement>(null);
  const { status, entries, sending, turn, candidateStates } = assistant;
  const online = status.value?.ready === true;
  const canSend = online && draftReady && !sending && !turn && !!text.trim();

  useEffect(() => {
    const scroll = messages.current;
    if (scroll) scroll.scrollTop = scroll.scrollHeight;
  }, [entries, open]);

  /** 只发送已确认草稿对应的修订与当前选区。 */
  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (!canSend) return;
    const sent = text;
    if (
      await assistant.send(
        sent.trim(),
        revision,
        reference ? [reference.id] : [],
      )
    ) {
      setText((current) => (current === sent ? "" : current));
    }
  }

  return (
    <aside className="canvas-assistant" aria-label="画布助手" hidden={!open}>
      <header>
        <strong>
          <Sparkles size={16} aria-hidden /> 画布助手
        </strong>
        <div className="assistant-actions">
          <button
            type="button"
            disabled={
              !!turn ||
              sending ||
              Object.values(candidateStates).some((state) =>
                state.endsWith("中"),
              )
            }
            onClick={assistant.reset}
          >
            新对话
          </button>
          <button
            type="button"
            className="canvas-icon"
            aria-label="关闭画布助手"
            onClick={onClose}
          >
            <X size={18} aria-hidden />
          </button>
        </div>
      </header>
      <div
        className="assistant-messages"
        ref={messages}
        role="log"
        aria-label="对话记录"
      >
        {status.loading && <p className="muted">正在检查助手状态…</p>}
        {status.error && (
          <p role="alert">
            {status.error}{" "}
            <button type="button" onClick={status.retry}>
              重新检查
            </button>
          </p>
        )}
        {status.value && !online && (
          <p className="muted">
            请联系平台管理员在「平台管理 → AI智能体」配置连接。{" "}
            <button type="button" onClick={status.retry}>
              重新检查
            </button>
          </p>
        )}
        {online && entries.length === 0 && (
          <p className="muted">
            描述你想添加的节点、修改的提示词或调整的连线。助手会先生成建议，等你确认后应用。
          </p>
        )}
        {entries.map((entry, index) => {
          const candidate =
            entry.kind === "preview" ? entry.candidate_id : undefined;
          const base =
            entry.kind === "preview" ? entry.base_revision : undefined;
          const state = candidate ? candidateStates[candidate] : undefined;
          return (
            <article
              key={index}
              className={"assistant-message assistant-message-" + entry.kind}
            >
              {candidate && <strong>修改建议 · 修订 {base}</strong>}
              {entry.text && <p>{entry.text}</p>}
              {candidate &&
                base !== undefined &&
                (state ? (
                  <span>{state}</span>
                ) : (
                  <div className="assistant-actions">
                    <button
                      type="button"
                      disabled={!draftReady || base !== revision}
                      onClick={() =>
                        void assistant.resolveCandidate(candidate, () =>
                          onApply(candidate, base),
                        )
                      }
                    >
                      应用建议
                    </button>
                    <button
                      type="button"
                      onClick={() => void assistant.resolveCandidate(candidate)}
                    >
                      放弃
                    </button>
                    {base !== revision && (
                      <small className="muted">草稿已变化，请重新生成。</small>
                    )}
                  </div>
                ))}
            </article>
          );
        })}
        {turn && <p className="muted">助手正在处理…</p>}
      </div>
      {assistant.error && (
        <p role="alert">
          {assistant.error}{" "}
          {turn && (
            <button type="button" onClick={assistant.reconnect}>
              重连
            </button>
          )}
        </p>
      )}
      {assistant.candidateError && (
        <p role="alert">{assistant.candidateError}</p>
      )}
      <form className="assistant-compose" onSubmit={submit}>
        {reference && (
          <button
            type="button"
            className="assistant-reference"
            aria-label={"移除引用：" + reference.title}
            onClick={() => setExcluded(reference.id)}
          >
            <FileText size={14} aria-hidden />
            <span>{reference.title}</span>
            <X size={14} aria-hidden />
          </button>
        )}
        <textarea
          aria-label="助手消息"
          placeholder="说说你想在画布上做什么"
          rows={3}
          maxLength={4000}
          value={text}
          onChange={(event) => setText(event.target.value)}
        />
        <div className="assistant-actions">
          <small className="muted">
            {!draftReady
              ? "等待草稿保存"
              : reference
                ? "引用所选节点"
                : "基于当前画布"}
          </small>
          {turn ? (
            <button
              type="button"
              disabled={assistant.stopping}
              onClick={() => void assistant.stop()}
            >
              停止
            </button>
          ) : (
            <button
              type="submit"
              className="canvas-icon"
              disabled={!canSend}
              aria-label="发送消息"
            >
              <ArrowUp size={18} aria-hidden />
            </button>
          )}
        </div>
      </form>
    </aside>
  );
}
