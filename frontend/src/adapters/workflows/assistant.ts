import { jsonBody, request, requestWithoutBody } from "../shared/http";
import { readEvents } from "../shared/sse";
import type { Draft } from "./drafts";

/** 本轮发送绑定客户端消息标识和最新服务端草稿。 */
export type TurnInput = {
  client_message_id: string;
  conversation_id?: string;
  text: string;
  base_revision: number;
  selection: string[];
};

/** 本地对话和轮次引用；不含七牛会话信息。 */
export type TurnRef = { conversation_id: string; turn_id: string };

/** 画布只消费本地安全事件。 */
export type AssistantEvent = {
  kind: "progress" | "message" | "preview" | "error" | "done";
  text?: string;
  candidate_id?: string;
  base_revision?: number;
};

/** 构造当前账号下的工作流助手地址。 */
export function canvasAssistant(workflow: string) {
  const path =
    "/internal" + "/workflows/" + encodeURIComponent(workflow) + "/assistant";
  return {
    /** 读取当前画布的助手可用状态。 */
    status: (signal: AbortSignal) =>
      request<{ ready: boolean }>(path + "/status", { signal }),
    /** 显式提交一轮；订阅或重连不会调用该接口。 */
    start: (input: TurnInput) =>
      request<TurnRef>(path + "/turns", jsonBody("POST", input)),
    /** 按序号订阅已接受的轮次。 */
    events: (
      turn: string,
      after: number,
      signal: AbortSignal,
      handle: (id: number, event: AssistantEvent) => void,
    ) =>
      readEvents(
        path + "/turns/" + encodeURIComponent(turn) + "/events?after=" + after,
        signal,
        (id, data) => handle(id, JSON.parse(data) as AssistantEvent),
      ),
    /** 将明确确认的候选按原修订提交。 */
    apply: (id: string, revision: number) =>
      request<Draft>(
        path + "/candidates/" + encodeURIComponent(id) + "/apply",
        jsonBody("POST", { expected_revision: revision }),
      ),
    /** 放弃候选图。 */
    dismiss: (id: string) =>
      requestWithoutBody(
        path + "/candidates/" + encodeURIComponent(id) + "/dismiss",
        { method: "POST" },
      ),
    /** 停止当前助手轮次。 */
    stop: (turn: string) =>
      requestWithoutBody(
        path + "/turns/" + encodeURIComponent(turn) + "/stop",
        { method: "POST" },
      ),
  };
}
