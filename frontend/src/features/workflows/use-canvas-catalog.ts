/** 画布独立维护可添加候选与已引用节点的定义。 */
import type { Operator } from "../../adapters/operators/catalog";
import { useCatalog } from "../operators/use-catalog";

/** 工具栏、右键及拖线共用同一份可添加节点目录。 */
export type NodeCatalog = {
  items: Operator[];
  loading: boolean;
  error?: string;
  retry: () => void;
};

/** 新增节点与广场版本一致，完整画布目录用于解析已有图。 */
export function useCanvasCatalog() {
  const gallery = useCatalog("gallery");
  const canvas = useCatalog("canvas");
  const datasetInput = canvas.items.find(
    (item) =>
      item.source === "BUILTIN" && item.operator_id === "pi.dataset_read",
  );

  /** 单个目录失败时只重读失败的来源，保留已成功的结果。 */
  function retry() {
    if (gallery.error) {
      gallery.retry();
    }
    if (canvas.error) {
      canvas.retry();
    }
  }

  const nodeCatalog: NodeCatalog = {
    items: datasetInput ? [datasetInput, ...gallery.items] : gallery.items,
    loading: gallery.loading || canvas.loading,
    error: gallery.error ?? canvas.error,
    retry,
  };
  // 广场和画布分别读取；新发布版本可能先出现在广场的响应中。
  return { nodeCatalog, definitions: [...gallery.items, ...canvas.items] };
}
