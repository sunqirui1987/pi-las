import type { DatasetPreview } from "../../adapters/datasets/datasets";

/** 展示 Episode 索引和相机时间窗，不向浏览器暴露共享视频地址。 */
export function DatasetPreviewPanel({ preview }: { preview: DatasetPreview }) {
  return (
    <section className="card dataset-preview" aria-label="样本预览结果">
      <h2>Episode 预览</h2>
      {preview.empty && <p role="status">目录为空，尚未发现对象。</p>}
      {!preview.empty && !preview.samples.length && (
        <p role="status">没有可读的 LeRobot v3。</p>
      )}
      {preview.samples.length > 0 && (
        <>
          <p className="muted">
            显示 {preview.samples.length} 条样本，不代表全量统计。
          </p>
          <ul>
            {preview.samples.map((sample) => (
              <li key={sample.sample_id}>
                <details>
                  <summary>Episode {sample.episode.episode_index}</summary>
                  <dl>
                    <div>
                      <dt>帧数</dt>
                      <dd>{sample.episode.length}</dd>
                    </div>
                    <div>
                      <dt>帧率</dt>
                      <dd>{sample.episode.fps} FPS</dd>
                    </div>
                    {sample.episode.cameras.map((camera) => (
                      <div key={camera.camera_key}>
                        <dt>{camera.camera_key}</dt>
                        <dd>
                          [{camera.from_seconds}, {camera.to_seconds}) 秒
                        </dd>
                      </div>
                    ))}
                  </dl>
                </details>
              </li>
            ))}
          </ul>
        </>
      )}
      {preview.issues.length > 0 && (
        <>
          <h3>读取问题</h3>
          <ul>
            {preview.issues.map((issue) => (
              <li key={JSON.stringify(issue)}>
                {issue.key}：{issue.reason}
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}
