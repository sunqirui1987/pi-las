/** 容器预览按真实文件列出解析摘要。有 ROS 2 清单时另列每个话题和消息数。 */
import { Files } from "lucide-react";
import type { DatasetPreview } from "../../adapters/datasets/datasets";
import { formatLabel } from "./dataset-metadata";
import "./container-preview.css";

/** 文件页不共用视频样本编号，不推测容器里不存在的 Episode。 */
export function ContainerPreview({
  data,
  onPage,
}: {
  data: DatasetPreview;
  /** 按文件页读取，服务端重新校验存储授权。 */
  onPage: (page: number) => void;
}) {
  const pages = Math.ceil(data.total / data.page_size);
  return (
    <section className="card container-preview" aria-label="文件预览">
      <header className="recording-title">
        <h2>
          <Files size={18} aria-hidden />
          {formatLabel(data.format)} 文件预览
        </h2>
        <span>{data.total} 个文件</span>
      </header>
      <p className="muted">
        在工作流中将输入直接连接到输出，即可生成 LeRobot V3
        数据集。运行前会核对通道和时间轴。
      </p>
      <div className="recording-table">
        <table>
          <thead>
            <tr>
              <th>文件</th>
              <th>解析摘要</th>
              <th>字节数</th>
            </tr>
          </thead>
          <tbody>
            {data.containers?.map((file) => (
              <tr key={file.name}>
                <td>{file.name}</td>
                <td>{file.detail}</td>
                <td>{file.size.toLocaleString("zh-CN")}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {pages > 1 && (
        <div className="recording-controls">
          <button
            type="button"
            disabled={data.page <= 1}
            onClick={() => onPage(data.page - 1)}
          >
            上一页
          </button>
          <span>
            {data.page} / {pages}
          </span>
          <button
            type="button"
            disabled={data.page >= pages}
            onClick={() => onPage(data.page + 1)}
          >
            下一页
          </button>
        </div>
      )}
      {data.topics && (
        <div className="recording-table">
          <table aria-label="ROS 2 话题清单">
            <thead>
              <tr>
                <th>话题</th>
                <th>消息类型</th>
                <th>编码</th>
                <th>消息数</th>
              </tr>
            </thead>
            <tbody>
              {data.topics.map((topic, i) => (
                <tr key={i}>
                  <td>{topic.name}</td>
                  <td>{topic.type}</td>
                  <td>{topic.encoding}</td>
                  <td>{topic.samples}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
