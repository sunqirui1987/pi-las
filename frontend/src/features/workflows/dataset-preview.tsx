/** 画布复用数据集预览，切换来源不会提交任务。 */
import { Modal } from "../../components/modal";
import { SampleBrowser } from "../datasets/sample-browser";

/** 打开时只请求所选来源的预览。切换来源替换一根连线，不触发运行。 */
export function DatasetPreview({
  source,
  inputID,
  additional,
  outputID,
  historical,
  onSource,
  onClose,
}: {
  source?: string;
  inputID: string;
  additional: { id: string; label: string; dataset?: string }[];
  outputID?: string;
  historical: boolean;
  /** 将预览连接到输入或输出端点。 */
  onSource: (id: string) => void;
  /** 关闭预览并释放播放器。 */
  onClose: () => void;
}) {
  const id =
    source === "output"
      ? outputID
      : source === "input"
        ? inputID
        : additional.find((n) => n.id === source)?.dataset;
  return (
    <Modal
      wide
      title="数据集预览"
      onClose={onClose}
      headerAction={
        <select
          aria-label="预览来源"
          value={source ?? ""}
          onChange={(event) => onSource(event.target.value)}
        >
          {!source && (
            <option disabled value="">
              请选择数据集
            </option>
          )}
          <option value="input">输入数据集</option>
          {additional.map((node) => (
            <option key={node.id} value={node.id}>
              {node.label}
            </option>
          ))}
          <option value="output">
            {historical ? "输出数据集（历史运行）" : "输出数据集"}
          </option>
        </select>
      }
    >
      {!source && <p>请选择要预览的数据集。</p>}
      {source && !id && (
        <p>
          {source === "output"
            ? "本次运行还没有可预览的输出。"
            : "请先在输入数据集节点选择数据集。"}
        </p>
      )}
      {source && id && <SampleBrowser key={id} id={id} />}
    </Modal>
  );
}
