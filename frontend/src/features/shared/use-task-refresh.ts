/** 共享任务状态查询的刷新间隔。 */
import { useEffect } from "react";

/** 每次成功读取结束后等待的毫秒数。 */
export const taskRefreshDelayMs = 3000;

/** 只有当前视图传入已读到的结果时才安排下一次刷新。 */
export function useTaskRefresh<T>(value: T | undefined, refresh: () => void) {
  useEffect(() => {
    if (value === undefined) return;
    const timer = window.setTimeout(refresh, taskRefreshDelayMs);
    return () => window.clearTimeout(timer);
  }, [value, refresh]);
}

/** 只通知列表重新读取当前成员的可见回执，不在页面之间传递任务信息。 */
const visibilityChanged = "pilas-task-visibility";

/** 清空、移除或撤销已提交后，通知同页和同源标签页重读。 */
export function notifyTaskVisibility() {
  if (typeof window.BroadcastChannel === "function") {
    const channel = new window.BroadcastChannel(visibilityChanged);
    channel.postMessage(null);
    channel.close();
    return;
  }
  window.dispatchEvent(new window.Event(visibilityChanged));
}

/** 订阅任务可见性变更，其他标签页也只从服务端读取本人结果。 */
export function useTaskVisibilityRefresh(refresh: () => void) {
  useEffect(() => {
    window.addEventListener(visibilityChanged, refresh);
    const channel =
      typeof window.BroadcastChannel === "function"
        ? new window.BroadcastChannel(visibilityChanged)
        : undefined;
    channel?.addEventListener("message", refresh);
    return () => {
      window.removeEventListener(visibilityChanged, refresh);
      channel?.close();
    };
  }, [refresh]);
}
