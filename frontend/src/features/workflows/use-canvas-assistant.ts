"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import {
  canvasAssistant,
  type AssistantEvent,
  type TurnInput,
} from "../../adapters/workflows/assistant";
import { ApiError } from "../../adapters/shared/http";
import { useResource } from "../shared/use-resource";

/** 聊天记录独立于草稿与画布选区。 */
export type ChatEntry = AssistantEvent | { kind: "user"; text: string };

/** 管理一轮消息的提交和订阅；网络失败时复用原发送标识。 */
export function useCanvasAssistant(workflow: string) {
  const api = useMemo(() => canvasAssistant(workflow), [workflow]);
  const status = useResource(api.status);
  const [entries, setEntries] = useState<ChatEntry[]>([]);
  const [conversation, setConversation] = useState<string>();
  const [turn, setTurn] = useState<string>();
  const [sending, setSending] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [error, setError] = useState("");
  const [candidateStates, setCandidateStates] = useState<
    Record<string, "应用中" | "放弃中" | "已应用" | "已放弃">
  >({});
  const [candidateError, setCandidateError] = useState("");
  const candidateBusy = useRef(new Set<string>());
  const [retryStream, setRetryStream] = useState(0);
  const pending = useRef<TurnInput>(null);
  const sendingRef = useRef(false);
  const cursor = useRef(0);

  useEffect(() => {
    if (!turn) return;
    const controller = new AbortController();
    const id = turn;
    /** 关闭后重新订阅，保持序号，不发起新对话。 */
    async function consume() {
      for (
        let attempt = 0;
        !controller.signal.aborted && attempt < 20;
        attempt++
      ) {
        let terminal = false;
        const completed = await api.events(
          id,
          cursor.current,
          controller.signal,
          (sequence, event) => {
            if (controller.signal.aborted || sequence <= cursor.current) return;
            cursor.current = sequence;
            if (
              event.kind !== "progress" &&
              (event.text || event.candidate_id)
            ) {
              setEntries((previous) => [...previous, event]);
            }
            if (event.kind === "error" || event.kind === "done") {
              terminal = true;
              if (event.kind === "error" || event.text === "已停止本轮")
                setConversation(undefined);
            }
          },
        );
        if (controller.signal.aborted) return;
        if (terminal || completed) {
          setTurn(undefined);
          return;
        }
      }
      if (!controller.signal.aborted) setError("事件流尚未结束，请重新连接。");
    }
    void consume().catch((failure: unknown) => {
      if (!controller.signal.aborted)
        setError(
          failure instanceof Error ? failure.message : "订阅中断，请重新连接。",
        );
    });
    return () => controller.abort();
  }, [api, turn, retryStream]);

  /** 提交新消息，或者重试尚未确认的同一条消息。 */
  async function send(text: string, revision: number, selection: string[]) {
    if (turn || sendingRef.current) return false;
    const existing = pending.current;
    const input =
      existing?.text === text
        ? existing
        : {
            text,
            client_message_id: crypto.randomUUID(),
            conversation_id: conversation,
            base_revision: revision,
            selection,
          };
    pending.current = input;
    sendingRef.current = true;
    setSending(true);
    setError("");
    try {
      const result = await api.start(input);
      pending.current = null;
      cursor.current = 0;
      setEntries((previous) => [...previous, { kind: "user", text }]);
      setConversation(result.conversation_id);
      setTurn(result.turn_id);
      return true;
    } catch (failure) {
      if (failure instanceof ApiError && failure.status < 500)
        pending.current = null;
      setError(
        failure instanceof Error ? failure.message : "消息未确认，请重试。",
      );
      return false;
    } finally {
      sendingRef.current = false;
      setSending(false);
    }
  }

  /** 请求停止，终态以服务端保存的事件为准。 */
  async function stop() {
    if (!turn || stopping) return;
    setStopping(true);
    setError("");
    try {
      await api.stop(turn);
      setConversation(undefined);
      reconnect();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "暂时无法确认是否已停止。",
      );
    } finally {
      setStopping(false);
    }
  }

  /** 续订本轮，不改变聊天记录。 */
  function reconnect() {
    setError("");
    setRetryStream((attempt) => attempt + 1);
  }

  /** 清空本地对话引用，下一条消息由服务端新建会话。 */
  function reset() {
    pending.current = null;
    setConversation(undefined);
    setEntries([]);
    setError("");
    setCandidateStates({});
    setCandidateError("");
    status.retry();
  }

  /** 更新候选时只改聊天状态；应用动作由编辑器使用共同提交锁执行。 */
  async function resolveCandidate(id: string, apply?: () => Promise<void>) {
    if (candidateBusy.current.has(id)) return;
    candidateBusy.current.add(id);
    setCandidateError("");
    setCandidateStates((states) => ({
      ...states,
      [id]: apply ? "应用中" : "放弃中",
    }));
    try {
      if (apply) await apply();
      else await api.dismiss(id);
      setCandidateStates((states) => ({
        ...states,
        [id]: apply ? "已应用" : "已放弃",
      }));
    } catch (failure) {
      setCandidateError(
        failure instanceof Error ? failure.message : "候选操作未确认，请重试。",
      );
      setCandidateStates((states) => {
        const next = { ...states };
        delete next[id];
        return next;
      });
    } finally {
      candidateBusy.current.delete(id);
    }
  }

  return {
    api,
    status,
    entries,
    sending,
    turn,
    stopping,
    stop,
    error,
    send,
    reconnect,
    reset,
    resolveCandidate,
    candidateStates,
    candidateError,
  };
}
