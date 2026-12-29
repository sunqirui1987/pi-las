/** 统一工作流目录、运行列表和运行详情的状态文案。 */
import type { RunStatus } from "../../adapters/workflows/workflows";

/** 将已持久化的运行状态映射为中文短标签。 */
export const runStatusText: Record<RunStatus, string> = {
  PENDING: "排队中",
  RUNNING: "运行中",
  COMPLETED: "成功",
  FAILED: "失败",
};
