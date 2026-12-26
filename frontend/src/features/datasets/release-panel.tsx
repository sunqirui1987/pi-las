/** 快速交付展示真实检查点，与下方原件预览明确分开。 */
import { useState } from "react";
import { CircleCheck, Circle, CircleAlert, Loader } from "lucide-react";
import type { Stage } from "../../adapters/datasets/release";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ReviewForm } from "./review-form";
import { useRelease } from "./use-release";

const stages: Record<Stage, [string, string]> = {
  SOURCE: ["读取原件", "检查目录、分片引用及自动读取权限。"],
  SDK: ["加载工具", "请管理员检查服务端 LeRobot SDK 和离线运行环境。"],
  NORMALIZE: ["标准化", "检查任务、轨迹维度、时间戳和数值。"],
  QUALITY: ["质检", "检查视频是否可解码，是否有缺帧、异常亮度或时间偏移。"],
  MASK: ["视频脱敏", "检查相机分辨率及 H.264 编码环境。"],
  FEATURES: ["特征提取", "检查动作数值和相机帧。"],
  ACCEPT: ["自动验收", "请检查验收阈值和轨迹指标。"],
  REVIEW: ["人工复核", "复核结果未通过一致性检查。"],
  VERIFY: ["SDK 验证", "官方加载器未通过，请检查数据集时间轴和训练字段。"],
  STORE: ["归档", "检查写入权限、128 MiB 交付上限与存储连接。"],
};
const labels = {
  NONE: "",
  QUEUED: "等待处理",
  RUNNING: "处理中",
  FAILED: "处理失败",
  REVIEW: "待人工复核",
  REJECTED: "未交付",
  READY: "可冻结",
  FROZEN: "v1 已冻结",
};

/** 普通目录没有快速任务；只允许对服务端已验证的摘要进行二次确认。 */
export function ReleasePanel({ id }: { id: string }) {
  const { view, error, busy, refresh, submit, review } = useRelease(id);
  const [confirm, setConfirm] = useState(false);
  if (view?.status === "NONE") {
    return null;
  }
  const stage = view?.stage;
  const status = view?.status;
  const report = view?.report;
  const plan = view?.plan;
  const steps = Object.entries(stages).filter(
    ([key]) => key !== "REVIEW" || plan?.human,
  );
  const current = steps.findIndex(([key]) => key === stage);
  const ready = status === "READY" || status === "FROZEN";
  return (
    <section
      className="card dataset-summary release-panel"
      aria-label="自动处理进度"
    >
      <div className="dataset-actions">
        <h2>自动处理</h2>
        <span className="pill" role="status">
          {status ? labels[status] : "读取进度"}
        </span>
        {ready && (
          <button
            className="primary"
            disabled={busy}
            onClick={() => {
              if (status === "READY") {
                setConfirm(true);
              } else {
                void submit();
              }
            }}
          >
            {busy
              ? "请稍候…"
              : status === "READY"
                ? "冻结版本"
                : "下载 LeRobot v3"}
          </button>
        )}
      </div>
      {error && (
        <Feedback
          kind="error"
          action={
            <button disabled={busy} onClick={refresh}>
              刷新状态
            </button>
          }
        >
          {error}
        </Feedback>
      )}
      {view && (
        <ol className="release-steps">
          {steps.map(([key, [label]], index) => {
            const done = ready || index < current;
            const active = index === current && status === "RUNNING";
            const failed = index === current && status === "FAILED";
            let Icon = Circle;
            let state = "等待";
            if (done) {
              Icon = CircleCheck;
              state = "完成";
            } else if (active) {
              Icon = Loader;
              state = "执行中";
            } else if (failed) {
              Icon = CircleAlert;
              state = "失败";
            }
            return (
              <li
                key={key}
                data-state={state}
                aria-label={label + "：" + state}
                aria-current={active ? "step" : undefined}
              >
                <Icon size={16} aria-hidden />
                {label}
              </li>
            );
          })}
        </ol>
      )}
      {plan && (
        <p>
          {plan.version ? "工作流 v" + plan.version : "内置工作流"} ·{" "}
          {plan.faces ? "正脸遮盖" : "全画面打码"} · 至少 {plan.min_frames} 帧 ·
          亮度 ≥ {plan.min_brightness} · 动作均方根上限 {plan.max_rms ?? "不限"}
        </p>
      )}
      {view && status === "REVIEW" && (
        <ReviewForm
          key={view.revision}
          view={view}
          busy={busy}
          onSubmit={review}
        />
      )}
      {status === "REJECTED" && (
        <p>没有通过验收的录制。本批已停止，未生成版本。</p>
      )}
      {status === "FAILED" && stage && (
        <Feedback kind="error">
          {stages[stage][0]}未完成。{stages[stage][1]}
        </Feedback>
      )}
      {report && (
        <>
          <p>
            已通过 LeRobot {report.sdk} 加载校验 · {report.episodes.length} 条
            Episode · {report.cameras} 个相机 · {report.recipe} · 排除{" "}
            {report.excluded} 条
          </p>
          <div className="table-scroll release-metrics">
            <table className="collection-table" aria-label="录制特征">
              <thead>
                <tr>
                  <th>Episode</th>
                  <th>原始编号</th>
                  <th>验收</th>
                  <th>帧数</th>
                  <th>平均亮度（0–255）</th>
                  <th>动作均方根</th>
                </tr>
              </thead>
              <tbody>
                {report.episodes.map((ep) => (
                  <tr key={ep.index}>
                    <td>{ep.index}</td>
                    <td>{ep.source_index}</td>
                    <td>{ep.decision === "HUMAN" ? "人工" : "自动"}</td>
                    <td>{ep.frames}</td>
                    <td>{ep.brightness.toFixed(2)}</td>
                    <td>{ep.action_rms.toFixed(4)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="muted">
            交付包无音轨。保留任务文本和标准轨迹，不含额外自定义字段。下方预览为原件。
          </p>
          {view.frozen_at && (
            <p>冻结于 {new Date(view.frozen_at).toLocaleString()}</p>
          )}
          <code>SHA-256 · {view.sha256}</code>
        </>
      )}
      {confirm && report && (
        <Modal
          title="冻结版本 v1"
          description="冻结后不可修改或替换。"
          busy={busy}
          onClose={() => setConfirm(false)}
        >
          <p>
            将通过验收的 {report.episodes.length}{" "}
            条录制冻结为一个版本，请先确认处理结果及任务文本可交付。
          </p>
          <button
            className="primary"
            onClick={() => {
              setConfirm(false);
              void submit();
            }}
          >
            确认冻结
          </button>
        </Modal>
      )}
    </section>
  );
}
