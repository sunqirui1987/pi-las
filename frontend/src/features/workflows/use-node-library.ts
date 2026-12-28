/** 复用节点草稿编辑与版本选择的状态。 */
import { useCallback, useState } from "react";
import {
  getNode,
  listNodes,
  saveNode,
  type NodeSpec,
  type WorkNode,
} from "../../adapters/workflows/workflows";
import { useResource } from "../shared/use-resource";

/** 节点库区分读取已发布版本和编辑草稿。 */
export function useNodeLibrary() {
  const [selection, setSelection] = useState<{
    id: string;
    version: number;
  } | null>(null);
  const [notice, setNotice] = useState("");
  const list = useResource(listNodes);
  const load = useCallback(
    (signal: AbortSignal) =>
      selection
        ? getNode(selection.id, selection.version, signal)
        : Promise.resolve(null),
    [selection],
  );
  const detail = useResource(load);

  /** 成功提交后刷新可复用版本目录，编辑器自身保留新的草稿修订。 */
  function committed(message: string) {
    setNotice(message);
    list.refresh();
  }
  return { list, detail, selection, setSelection, notice, committed };
}

/** 受控编辑器保留未提交内容，服务端按原修订拒绝冲突。 */
export function useNodeDraft(
  initial: WorkNode | null,
  onSave: (message: string) => void,
) {
  const [item, setItem] = useState(initial);
  const [name, setName] = useState(initial?.name ?? "");
  const [parameters, setParameters] = useState(
    initial?.spec.parameters.join(", ") ?? "",
  );
  const [steps, setSteps] = useState(initial?.spec.steps ?? []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 复制系统或成员版本时开始一份没有共享编号的新草稿。 */
  function copy() {
    setItem(null);
    setName(name + " 副本");
    setError("");
  }

  /** 保存后用返回的修订处理后续编辑。 */
  async function submit(publish: boolean) {
    setBusy(true);
    setError("");
    const spec: NodeSpec = {
      parameters: parameters
        .split(/[,，]/)
        .map((value) => value.trim())
        .filter(Boolean),
      steps,
    };
    try {
      const saved = await saveNode(
        item?.node_id ?? "",
        name,
        item?.revision ?? 0,
        spec,
        publish,
      );
      setItem(saved);
      onSave(publish ? "工作节点版本已发布" : "节点草稿已保存");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "保存节点失败。");
    } finally {
      setBusy(false);
    }
  }
  return {
    item,
    name,
    setName,
    parameters,
    setParameters,
    steps,
    setSteps,
    busy,
    error,
    copy,
    submit,
  };
}
