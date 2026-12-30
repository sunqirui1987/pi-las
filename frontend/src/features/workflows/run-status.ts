/** 从同一份持久化回执推导画布、运行记录和节点结果，不写入编辑图。 */
import type {
  Run,
  RunMode,
  RunStatus,
  RunStep,
} from "../../adapters/workflows/workflows";

/** 控制台运行状态的统一短标签。 */
export const runStatusText: Record<RunStatus, string> = {
  PENDING: "排队中",
  RUNNING: "运行中",
  COMPLETED: "成功",
  FAILED: "失败",
};

/** 与画布操作对应的运行范围。 */
export const runModeText: Record<RunMode, string> = {
  all: "运行全部",
  node: "运行此节点",
  through: "运行至此",
};

/** 视觉状态区分等待、正在处理和已结束的节点。 */
export type Phase =
  | "idle"
  | "waiting"
  | "running"
  | "done"
  | "failed"
  | "skipped"
  | "reused"
  | "blocked";

/** 进度条按步骤推进，卡片数字只统计完整完成的 Episode。 */
export type NodeProgress = {
  phase: Phase;
  label: string;
  detail?: string;
  completed?: number;
  total?: number;
  episode?: number;
  reused?: number;
  stepsDone?: number;
  stepCount?: number;
};

/** focus 指向本次运行中最需要关注的步骤，局部运行不包含输出。 */
export type RunProgress = {
  cards: Map<string, NodeProgress>;
  focus?: RunStep;
  done: number;
  total: number;
  publishing: boolean;
};

/** 终态回执中的剩余待处理步骤不会再被调度。 */
export function stepResultStatus(step: RunStep, run: Run) {
  if (step.reused) return "缓存复用";
  if (step.status === "COMPLETED") return "已完成";
  if (run.status === "FAILED" && step.status === "PENDING") return "未执行";
  if (run.status === "FAILED" && step.status === "RUNNING") return "已中止";
  if (step.status === "PENDING" && run.status === "RUNNING") return "等待执行";
  return runStatusText[step.status];
}

/** 未取得新回执、输入切换或有未保存的画布修改时，上一份回执只可作历史查看。 */
export function isHistoricalRun(
  run: Run | undefined,
  datasetID: string,
  revision: number,
  unsaved: boolean,
  unconfirmed: boolean,
) {
  if (unconfirmed) {
    return true;
  }
  return (
    !!run &&
    (run.input_dataset_id !== datasetID || run.revision !== revision || unsaved)
  );
}

/** 按服务端步骤顺序分组，回执详情与进度共用同一条目边界。 */
export function groupSteps<K extends "episode" | "node_id">(
  steps: RunStep[],
  field: K,
) {
  const groups = new Map<RunStep[K], RunStep[]>();
  for (const step of steps) {
    const key = step[field];
    const group = groups.get(key);
    if (group) {
      group.push(step);
    } else {
      groups.set(key, [step]);
    }
  }
  return groups;
}

/** 每条 Episode 的全部内部步骤完成后，才计入节点的完成数。 */
function workProgress(
  run: Run,
  steps: RunStep[],
  focus?: RunStep,
): NodeProgress {
  const groups = [...groupSteps(steps, "episode").values()];
  const finished = groups.filter((group) =>
    group.every((step) => step.status === "COMPLETED"),
  );
  const reused = finished.filter((group) =>
    group.every((step) => step.reused),
  ).length;
  const counts = {
    completed: finished.length,
    total: groups.length,
    reused,
    stepsDone: steps.filter((step) => step.status === "COMPLETED").length,
    stepCount: steps.length,
  };
  const failure = steps.find((step) => step.status === "FAILED");
  if (failure)
    return {
      ...counts,
      phase: "failed",
      label: "运行失败",
      episode: failure.episode,
    };
  if (finished.length === groups.length) {
    if (reused === groups.length)
      return { ...counts, phase: "reused", label: "已复用" };
    return { ...counts, phase: "done", label: "已完成" };
  }
  if (run.status === "FAILED") {
    const started =
      counts.stepsDone > 0 || steps.some((step) => step.status === "RUNNING");
    return {
      ...counts,
      phase: "skipped",
      label: started ? "已中止" : "未执行",
    };
  }
  if (run.status === "PENDING")
    return { ...counts, phase: "waiting", label: "排队中" };
  if (focus?.node_id === steps[0].node_id) {
    return {
      ...counts,
      phase: "running",
      label: focus.status === "RUNNING" ? "运行中" : "准备中",
      episode: focus.episode,
    };
  }
  return { ...counts, phase: "waiting", label: "等待上游" };
}

/** 只有整链成功且实际返回结果编号时，才把输出标成已发布。 */
function outputProgress(run: Run, publishing: boolean): NodeProgress {
  if (run.mode !== "all") return { phase: "skipped", label: "本次不发布" };
  if (run.status === "FAILED") return { phase: "failed", label: "未发布" };
  if (run.result_dataset_deleted)
    return { phase: "skipped", label: "结果已删除" };
  if (run.status === "COMPLETED") {
    return run.result_dataset_id
      ? { phase: "done", label: "已发布" }
      : { phase: "skipped", label: "未发布" };
  }
  if (publishing) return { phase: "running", label: "发布中" };
  return { phase: "waiting", label: "等待发布" };
}

/** 提交的首份回执不含步骤，收到布局前不能推断为直连或范围外。 */
export function summarizeRun(run: Run): RunProgress {
  const steps = run.steps ?? [];
  const cards = new Map<string, NodeProgress>();
  const done = steps.filter((step) => step.status === "COMPLETED").length;
  const focus =
    run.status === "FAILED"
      ? steps.find((step) => step.status === "FAILED")
      : (steps.find((step) => step.status === "RUNNING") ??
        steps.find((step) => step.status === "PENDING"));
  const publishing =
    run.mode === "all" &&
    run.status === "RUNNING" &&
    !!run.layout &&
    done === steps.length;
  const counts = run.layout?.counts;
  const count = counts?.input;
  if (!run.input_dataset_id && run.inputs) {
    cards.set("input", { phase: "skipped", label: "本次未包含" });
  } else {
    cards.set("input", {
      phase: "done",
      label: "已读取",
      detail: count !== undefined ? count + " 条 Episode" : undefined,
    });
  }
  cards.set("output", outputProgress(run, publishing));
  for (const [id, group] of groupSteps(steps, "node_id")) {
    cards.set(id, workProgress(run, group, focus));
  }
  for (const node of run.layout?.nodes ?? []) {
    if (cards.has(node.id)) continue;
    const size = counts?.[node.id];
    if (node.kind && size !== undefined) {
      // 数据卡只描述清单规模，算子是否完成仍由逐步回执决定。
      cards.set(node.id, {
        phase: "done",
        label: node.kind === "input" ? "已读取" : "已校验",
        detail: size + " 条 Episode",
      });
    } else {
      cards.set(node.id, { phase: "skipped", label: "本次未包含" });
    }
  }
  return { cards, focus, done, total: steps.length, publishing };
}

/** 启动和轮询共享同一次运行的当前条目，手动选择始终优先。 */
export function activeEpisode(steps: RunStep[], chosen?: number) {
  if (chosen !== undefined && steps.some((step) => step.episode === chosen))
    return chosen;
  return (
    steps.find((step) => step.status === "FAILED" || step.status === "RUNNING")
      ?.episode ??
    steps.find((step) => step.status === "PENDING")?.episode ??
    steps[0]?.episode
  );
}
