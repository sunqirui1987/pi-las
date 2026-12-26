/** 展示独立测试的真实数据选择与外发确认。 */
"use client";

import { Database } from "lucide-react";
import Link from "next/link";
import type { ModelTestSelection } from "../../adapters/admin/model-tests";
import { EmptyState, Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import type { useModelTest } from "./use-model-test";
import { useModelTestForm } from "./use-model-test-form";

/** 只有当前预览修订、相机和结果区都明确且经过一次确认时才提交。 */
export function ModelTestForm({
  test,
  initialSelection,
  modelId,
}: {
  test: ReturnType<typeof useModelTest>;
  initialSelection?: Partial<ModelTestSelection>;
  modelId?: string;
}) {
  const { source, ready, confirm, submit } = useModelTestForm(
    initialSelection,
    test.busy,
    test.start,
  );

  if (source.datasets.loading || source.datasets.error) {
    return <ResourceFeedback {...source.datasets} />;
  }
  if (!source.items.length) {
    return (
      <EmptyState
        icon={Database}
        title="暂无可用数据集"
        description="请先从已授权的存储目录登记一份 LeRobot V3 数据集。"
        action={<Link href="/datasets">前往数据集</Link>}
      />
    );
  }

  return (
    <>
      <form className="modal-form model-test-form" onSubmit={submit}>
        <p>
          输入一份已登记的 LeRobot V3 数据集，从中选一个 Episode 验证当前版本。
        </p>
        {modelId && (
          <p className="muted">
            当前模型：<code>{modelId}</code> · 需要支持 JPEG 图像输入
          </p>
        )}
        <label>
          输入数据集
          <select
            value={source.datasetId}
            disabled={test.busy}
            onChange={(event) =>
              source.selectDataset(event.currentTarget.value)
            }
          >
            <option value="">请选择数据集</option>
            {source.items.map((item) => (
              <option key={item.dataset_id} value={item.dataset_id}>
                {item.name}
              </option>
            ))}
          </select>
        </label>
        {source.datasetId && <ResourceFeedback {...source.preview} />}
        {source.preview.value && !source.preview.value.samples.length && (
          <p className="muted">该数据集中没有可测试的 Episode。</p>
        )}
        {source.sampleChanged && (
          <Feedback kind="error">
            上次测试的 Episode 已变化，请重新选择 Episode 和相机。
          </Feedback>
        )}
        <div className="model-test-scope">
          <label>
            Episode
            <select
              value={source.sampleId}
              disabled={test.busy || !source.preview.value?.samples.length}
              onChange={(event) =>
                source.selectSample(event.currentTarget.value)
              }
            >
              <option value="">请选择 Episode</option>
              {source.preview.value?.samples.map(({ sample_id, episode }) => (
                <option key={sample_id} value={sample_id}>
                  Episode {episode.episode_index} · {episode.length} 帧 ·{" "}
                  {episode.fps} FPS
                </option>
              ))}
            </select>
          </label>
          <label>
            取样相机
            <select
              value={source.cameraKey}
              disabled={test.busy || !source.sample?.episode.cameras?.length}
              onChange={(event) =>
                source.selectCamera(event.currentTarget.value)
              }
            >
              <option value="">请选择相机</option>
              {source.sample?.episode.cameras?.map((camera) => (
                <option key={camera.camera_key} value={camera.camera_key}>
                  {camera.camera_key}
                </option>
              ))}
            </select>
          </label>
        </div>
        {Boolean(source.preview.value?.samples.length) && (
          <small className="muted">最多显示前 20 条 Episode。</small>
        )}
        {source.sample && !source.sample.episode.cameras?.length && (
          <p className="muted">该 Episode 没有可测试的相机视频。</p>
        )}
        {source.camera && (
          <p className="muted">
            相机视频时间窗：{source.camera.from_seconds} 至{" "}
            {source.camera.to_seconds} 秒
          </p>
        )}
        <ResourceFeedback {...source.locations} />
        {source.locations.value && !source.targets.length ? (
          <p>
            暂无可用结果区，请先配置<a href="/admin/storage">平台存储</a>。
          </p>
        ) : (
          <label>
            测试结果区
            <select
              value={source.targetId}
              disabled={test.busy || !source.targets.length}
              onChange={(event) =>
                source.selectTarget(event.currentTarget.value)
              }
            >
              <option value="">请选择结果区</option>
              {source.targets.map((target) => (
                <option key={target.connection_id} value={target.connection_id}>
                  {target.bucket}/{target.prefix}
                </option>
              ))}
            </select>
          </label>
        )}
        <p className="muted">
          测试只将所选相机最多 16 张抽样画面发给七牛。通过后，所选 Episode
          的轨迹、所有相机和模型标签将写入隔离结果，不进入共享数据集目录。
        </p>
        <label className="model-test-confirm">
          <input
            type="checkbox"
            checked={ready}
            disabled={test.busy || !source.selection}
            onChange={(event) => confirm(event.currentTarget.checked)}
          />
          确认发送所选相机的抽样画面到七牛
        </label>
        {test.error && <Feedback kind="error">{test.error}</Feedback>}
        <div className="modal-actions">
          <button className="primary" disabled={!ready || test.busy}>
            {test.busy ? "正在提交…" : "运行测试"}
          </button>
        </div>
      </form>
    </>
  );
}
