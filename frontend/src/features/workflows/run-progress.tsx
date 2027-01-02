/** 画布概览和节点使用相同的图标和状态语义，颜色只做辅助。 */
import { workflowFailure } from "../../adapters/workflows/failure";
import Link from "next/link";
import {
  ArrowUpRight,
  AlertCircle,
  CheckCircle2,
  CircleDashed,
  Clock3,
  Crosshair,
  LoaderCircle,
  MinusCircle,
  Repeat2,
} from "lucide-react";
import type { Run } from "../../adapters/workflows/workflows";
import { runStatusText, type Phase, type RunProgress } from "./run-status";

/** 不依赖动效也能区分执行状态。 */
const icons = {
  idle: CircleDashed,
  waiting: Clock3,
  running: LoaderCircle,
  done: CheckCircle2,
  failed: AlertCircle,
  skipped: MinusCircle,
  reused: Repeat2,
  blocked: AlertCircle,
};

/** 状态图标旁始终显示文字。 */
export function StatusMark({ phase }: { phase: Phase }) {
  const Icon = icons[phase];
  return <Icon className="studio-state-icon" size={14} aria-hidden />;
}

/** 仅在有回执时显示当前范围，历史运行不能定位到修订后的节点。 */
export function RunOverview({
  run,
  progress,
  historical,
  onResume,
  onLocate,
  onNavigate,
}: {
  run: Run;
  progress: RunProgress;
  historical: boolean;
  /** 只在同一画布和输入下继续已确认失败的整链运行。 */
  onResume?: () => void;
  /** 前往结果数据集之前检查是否还有未保存内容。 */
  onNavigate: (event: { preventDefault: () => void }) => void;
  /** 在当前画布中定位正在执行或失败的卡片。 */
  onLocate: (id: string) => void;
}) {
  const { focus, done, total, publishing } = progress;
  const phase = (
    {
      RUNNING: "running",
      PENDING: "waiting",
      COMPLETED: "done",
      FAILED: "failed",
    } as const
  )[run.status];
  const target = run.layout?.nodes.find(
    (node) => node.id === run.target_node_id,
  );
  const scope = { all: "全部节点", node: "单节点", through: "运行至此" }[
    run.mode
  ];
  const caption = focus
    ? focus.node_name + " · Episode " + focus.episode
    : target?.name;
  const position = focus?.node_id ?? (publishing ? "output" : target?.id);
  return (
    <section
      className="studio-overview"
      aria-label="运行概览"
      data-phase={phase}
    >
      <div className="studio-run-state" role="status">
        <StatusMark phase={phase} />
        {historical && "历史 · "}
        {publishing ? "发布中" : runStatusText[run.status]}
      </div>
      <span className="studio-run-scope">{scope}</span>
      {total > 0 && (
        <div className="studio-run-count">
          <progress aria-label="已完成的算子步骤" value={done} max={total} />
          <span>
            {done} / {total} 步
          </span>
        </div>
      )}
      {run.layout && !total && (
        <span>{run.inputs ? "合并发布" : "输入直连输出"}</span>
      )}
      {caption && (
        <span className="studio-current-step" title={caption}>
          {caption}
        </span>
      )}
      {run.status === "FAILED" && run.code && (
        <span
          className="studio-run-error"
          title={workflowFailure(run.code, true, focus)}
        >
          {workflowFailure(run.code, false, focus)}
        </span>
      )}
      {!historical &&
        onResume &&
        run.mode === "all" &&
        run.status === "FAILED" &&
        run.code !== "MODEL_RESULT_UNKNOWN" &&
        run.code !== "PROJECTION_INVALID" &&
        run.steps?.length &&
        !run.steps.some(
          (step) =>
            step.status === "RUNNING" ||
            [
              "MODEL_RESULT_UNKNOWN",
              "PROJECTION_INVALID",
              "OPERATOR_OUTPUT_INVALID",
            ].includes(step.code ?? ""),
        ) && (
          <button
            type="button"
            className="studio-locate"
            onClick={onResume}
            title="沿用本次成功步骤，只处理失败和未执行的部分"
          >
            {run.steps.every((step) => step.status === "COMPLETED")
              ? "仅重试发布"
              : "继续未完成步骤"}
          </button>
        )}
      {run.result_dataset_id && (
        <Link
          className="studio-locate"
          href={"/datasets/" + run.result_dataset_id}
          onNavigate={onNavigate}
        >
          {historical ? "历史数据集" : "查看结果数据集"}
          <ArrowUpRight size={14} aria-hidden />
        </Link>
      )}
      {run.result_dataset_deleted && <span>结果已删除</span>}
      {position && !historical && (
        <button
          type="button"
          className="studio-locate"
          onClick={() => onLocate(position)}
        >
          <Crosshair size={14} aria-hidden />
          定位节点
        </button>
      )}
    </section>
  );
}
