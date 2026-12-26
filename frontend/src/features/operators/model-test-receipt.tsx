/** 展示只读测试状态及隔离结果，发出预览与继续测试的意图。 */
"use client";

import Link from "next/link";
import type { ModelTestSelection } from "../../adapters/admin/model-tests";
import { Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import type { useModelTest } from "./use-model-test";
import { useModelTestPreview } from "./use-model-test-source";

/** 只有回执确认结果可读后，才显示预览和串联操作。 */
export function ModelTestReceipt({
  test,
  previewOpen,
  onTogglePreview,
  onNext,
}: {
  test: ReturnType<typeof useModelTest>;
  previewOpen: boolean;
  onTogglePreview: () => void;
  onNext: (selection?: Partial<ModelTestSelection>) => void;
}) {
  const result = test.result;
  const output = result?.output;
  if (test.pollError) {
    return (
      <Feedback
        kind="error"
        action={<button onClick={test.retry}>重新读取</button>}
      >
        {test.pollError}
      </Feedback>
    );
  }
  if (!result || result.status === "QUEUED") {
    return <Feedback kind="loading">测试已受理，正在等待执行…</Feedback>;
  }
  if (result.status === "RUNNING") {
    return <Feedback kind="loading">正在处理所选 Episode…</Feedback>;
  }
  if (result.status === "WRITING") {
    return <Feedback kind="loading">正在写入并校验结果数据集…</Feedback>;
  }
  if (result.status === "FAILED" || !output) {
    return (
      <Feedback
        kind="error"
        action={
          <button type="button" onClick={() => onNext(result.selection)}>
            返回测试表单
          </button>
        }
      >
        {result.error?.message ?? "测试未生成可读取的结果数据集。"}
        <small className="model-test-diagnostic">
          测试编号：<code>{result.test_id}</code>
          {result.error && (
            <>
              {" · "}诊断码：<code>{result.error.code}</code>
            </>
          )}
        </small>
      </Feedback>
    );
  }

  return (
    <>
      <div className="model-test-result" role="status">
        <strong>算子测试通过，结果数据集已写入并通过回读校验</strong>
        <span>
          {output.format.replaceAll("_", " ")} · {output.episode_count} 条
          Episode
        </span>
        {result.label && (
          <span>
            Episode 任务标签：<code>{result.label}</code>
          </span>
        )}
        <span>
          数据集 ID：<code>{output.dataset_id}</code>
        </span>
        <span>
          快照 ID：<code>{output.snapshot_id}</code>
        </span>
      </div>
      <p>
        如需处理完整数据集，请在<Link href="/workflows">工作流</Link>
        中使用此版本。
      </p>
      {previewOpen && <TestResultPreview datasetId={output.dataset_id} />}
      <div className="modal-actions">
        <button aria-expanded={previewOpen} onClick={onTogglePreview}>
          {previewOpen ? "收起结果预览" : "查看结果数据集"}
        </button>
        <button onClick={() => onNext()}>新建测试</button>
        <button
          className="primary"
          onClick={() => onNext({ dataset_id: output.dataset_id })}
        >
          用此结果继续测试
        </button>
      </div>
    </>
  );
}

/** 独立回读隔离结果预览，权限变化或对象变化时由服务端拒绝。 */
function TestResultPreview({ datasetId }: { datasetId: string }) {
  const preview = useModelTestPreview(datasetId);
  return (
    <section aria-label="结果数据集预览">
      <ResourceFeedback {...preview} />
      {preview.value?.samples.map(({ sample_id, episode }) => (
        <div key={sample_id}>
          <p>
            Episode {episode.episode_index} · {episode.length} 帧 ·{" "}
            {episode.fps} FPS
          </p>
          <ul>
            {episode.cameras.map((camera) => (
              <li key={camera.camera_key}>
                {camera.camera_key}：{camera.from_seconds}–{camera.to_seconds}{" "}
                秒
              </li>
            ))}
          </ul>
        </div>
      ))}
    </section>
  );
}
