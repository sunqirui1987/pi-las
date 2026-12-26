/** 管理数据集登记写入；同一次表单提交失败后沿用幂等键。 */
import { useRef } from "react";
import {
  deleteDataset,
  updateDataset,
  type DatasetEdit,
} from "../../adapters/datasets/datasets";

/** 弹窗关闭即结束本次操作，未关闭时可以安全重试。 */
export function useDatasetSettings(id: string) {
  const edit = useRef<{ payload: string; key: string }>(null);
  const deletion = useRef<string>(null);

  /** 只有完整提交载荷变化才重新生成幂等键。 */
  async function save(input: DatasetEdit) {
    const payload = JSON.stringify(input);
    if (edit.current?.payload !== payload) {
      edit.current = { payload, key: crypto.randomUUID() };
    }
    await updateDataset(id, input, edit.current.key);
  }

  /** 响应丢失时使用同一键获取原删除回执。 */
  async function remove() {
    deletion.current ??= crypto.randomUUID();
    await deleteDataset(id, deletion.current);
  }

  return { save, remove };
}
