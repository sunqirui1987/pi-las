/** 预检和版本详情使用同一套来源和质量说明。 */
import type { Plan } from "../../adapters/training-api/training";

/** 显示每个来源的原始控制轴，以便确认机位与划分。 */
export function Profile({ plan }: { plan: Plan }) {
  return (
    <div className="training-profile">
      {plan.sources.map((source) => {
        const profile = source.profile;
        const frames = source.lengths.reduce((sum, length) => sum + length, 0);
        return (
          <details key={source.alias}>
            <summary>
              {source.display_name || source.alias} · {frames.toLocaleString()}{" "}
              帧 · 训练 {source.train.length} / 验证 {source.validation.length}
            </summary>
            <p>
              {source.alias} · {profile.robot || "未声明机型"} · {profile.fps}{" "}
              FPS · 版本 {source.revision.slice(0, 12)}
            </p>
            {source.groups && (
              <p>
                导出分组　
                {[...new Set(source.groups.filter(Boolean))].join("、") ||
                  "全部重复"}
              </p>
            )}
            <p>已归并 {source.excluded?.length || 0} 条重复示范</p>
            <p>机位　{profile.cameras.join("、") || "无"}</p>
            <p>状态　{profile.state?.join("、") || "无"}</p>
            <p>动作　{profile.action?.join("、") || "无"}</p>
            <p>
              验证集序号　
              {source.validation.slice(0, 20).join("、") || "未预留"}
              {source.validation.length > 20 ? "…（完整序号见 SDK 清单）" : ""}
            </p>
          </details>
        );
      })}
    </div>
  );
}

/** 按来源提示标准目录缺失项，通用读取仍然可用。 */
export function ExportIssues({ plan }: { plan: Plan }) {
  const affected = plan.sources.filter(
    (source) => source.export_issues?.length,
  );
  if (!affected.length) {
    return null;
  }
  return (
    <div>
      <strong>可用 Python 读取，暂时无法导出完整的 LeRobot 训练目录</strong>
      {affected.map((source) => (
        <p key={source.alias}>
          {source.display_name || source.alias} ·{" "}
          {source.export_issues?.join("、")}
        </p>
      ))}
    </div>
  );
}

/** 固化版本使用服务端摘要。覆盖分与已有的样本置信度分别展示。 */
export function QualityReport({ plan }: { plan: Plan }) {
  const q = plan.quality;
  const groupCount = new Set(
    plan.sources.flatMap((source) => source.groups ?? []).filter(Boolean),
  ).size;
  if (!q) {
    return null;
  }
  return (
    <div className="training-quality">
      <strong>{plan.name}</strong>
      <ExportIssues plan={plan} />
      {q.review_required > 0 && (
        <p role="status">
          有 {q.review_required}{" "}
          条示范的质检或预检结果需要复核。发布会保留这些示范，可在 SDK 中用
          episode.review_required 筛选。
        </p>
      )}
      {q.frames > 0 && (
        <p>
          子任务指令覆盖 {q.subtask_frames.toLocaleString()} /{" "}
          {q.frames.toLocaleString()} 帧 （
          {((q.subtask_frames / q.frames) * 100).toFixed(1)}
          %）。未标注的帧使用总任务。
        </p>
      )}
      {groupCount > 1 && (
        <p>
          检测到 {groupCount} 种数据结构。导出时分成 {groupCount}{" "}
          个目录，分别统计。机型、帧率、机位、分辨率、单位或关节顺序不同的数据不会混在一起。
        </p>
      )}
      <small>
        版本 {plan.revision.slice(0, 12)} · {q.total} 条唯一示范 · 已去重{" "}
        {q.removed} 条
      </small>
      <details>
        <summary>
          完整性评分 {q.score} / 100　·　标注置信度{" "}
          {q.confidence == null
            ? "未评测"
            : (q.confidence * 100).toFixed(1) + "%"}
        </summary>
        <p className="muted">
          每项覆盖率各占 20 分。按唯一示范计算，相机 {q.camera} 条、状态{" "}
          {q.state} 条、控制动作 {q.action} 条、有效标注 {q.annotated}{" "}
          条、动作时间线 {q.timeline} 条。
        </p>
        <p className="muted">
          已有样本级置信度 {q.assessed} / {q.total}{" "}
          条。重复评测取较低值，再对已评测示范求平均。完整性分仅衡量资料覆盖，无法预测机器人成功率。
        </p>
        <p className="muted">完整版本摘要　{plan.revision}</p>
      </details>
    </div>
  );
}
