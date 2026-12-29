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
