/** 管理跨页选择、预检失效和训练数据的幂等发布。 */
import { useCallback, useEffect, useRef, useState } from "react";
import { getDataset, type Dataset } from "../../adapters/datasets/datasets";
import {
  inspectTraining,
  deleteRelease,
  saveTraining,
  trainingHistory,
  trainingRelease,
  type Plan,
  type Selection,
} from "../../adapters/training-api/training";

import { displayBoundToken } from "../../adapters/tokens/tokens";
import { useResource } from "../shared/use-resource";

/** 选择变化立即废弃旧修订。只读预检可取消，确认后写入只允许同一请求重试。 */
export function useTraining(initial: string) {
  const [selection, setSelection] = useState<Selection>({
    name: "",
    dataset_ids: initial ? [initial] : [],
    template: "python",
    horizon: 16,
    validation_percent: 25,
  });
  const [configuring, setConfiguring] = useState(false);
  const [names, setNames] = useState<Record<string, string>>({});
  const [conflict, setConflict] = useState<Plan>();

  const [preview, setPreview] = useState<Plan>();

  const [published, setPublished] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const controller = useRef<AbortController | null>(null);
  const saving = useRef(false);
  const key = useRef("");

  const first = useResource(
    useCallback(
      (signal: AbortSignal) =>
        initial ? getDataset(initial, signal) : Promise.resolve(undefined),
      [initial],
    ),
  );
  useEffect(() => () => controller.current?.abort(), []);

  /** 不允许正在提交时把已确认的选择换成另一批数据。 */
  function change(patch: Partial<Selection>) {
    if (saving.current) {
      return;
    }
    controller.current?.abort();
    setSelection({ ...selection, timeline_choices: undefined, ...patch });
    setBusy(false);
    setPreview(undefined);

    setError("");
    key.current = "";
  }

  /** 退回修改时先废弃预检，只有点击重新发布才清空所选数据。 */
  function back() {
    if (preview) {
      change({});
      return;
    }
    setError("");
    setConfiguring(false);
  }

  /** 返回本次选择时的名称，下载时仍以固定编号为准。 */
  function name(id: string) {
    const item = first.value;
    if (item?.dataset_id === id) {
      return item.display_name || item.name;
    }
    return names[id] || id;
  }

  /** 跨页按登记编号去重，移除后再选择追加到末尾。 */
  function toggle(id: string, item?: Dataset) {
    const ids = selection.dataset_ids;
    if (item) {
      setNames((previous) => ({
        ...previous,
        [id]: item.display_name || item.name,
      }));
    }
    change({
      dataset_ids: ids.includes(id)
        ? ids.filter((value) => value !== id)
        : [...ids, id],
    });
  }

  /** 预检失败保留表单，过期响应不改变最新选择。 */
  async function inspect(input: Selection = selection) {
    if (saving.current) {
      return;
    }
    controller.current?.abort();
    const operation = new AbortController();
    controller.current = operation;
    setError("");
    setPreview(undefined);

    setBusy(true);
    try {
      const result = await inspectTraining(input, operation.signal);
      if (!operation.signal.aborted) {
        if (
          result.overlaps?.length &&
          (!input.timeline_choices ||
            result.timeline_conflicts?.some(
              (entry) => !result.timeline_choices?.[entry.sample_id],
            ))
        ) {
          setConflict(result);
        } else {
          setPreview(result);
        }
      }
    } catch (reason) {
      if (!operation.signal.aborted) {
        setError(
          reason instanceof Error ? reason.message : "预检失败，请重试。",
        );
      }
    } finally {
      if (!operation.signal.aborted) {
        setBusy(false);
      }
    }
  }

  /** 关闭弹窗不更改勾选、模板和验证比例。 */
  function cancelResolution() {
    setConflict(undefined);
  }

  /** 接受服务器按示范归并的固定预检版本，仍需在下一步确认才会写入。 */
  function resolve(choices: Record<string, string> = {}) {
    if (Object.keys(choices).length) {
      const next = { ...selection, timeline_choices: choices };
      setSelection(next);
      key.current = "";
      setConflict(undefined);
      void inspect(next);
      return;
    }
    setPreview(conflict);
    setConflict(undefined);
  }

  /** 发布成功后返回固定版本，丢失回执时保留原幂等键。 */
  async function save() {
    if (!preview || saving.current || preview.issues.length) {
      return;
    }
    saving.current = true;
    setBusy(true);
    setError("");
    try {
      key.current ||= crypto.randomUUID();
      const result = await saveTraining(
        selection,
        preview.revision,
        key.current,
        Boolean(preview.overlaps?.length),
      );

      setPublished(true);
      return result;
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "发布失败，请重试。");
    } finally {
      saving.current = false;
      setBusy(false);
    }
  }

  return {
    published,
    selection,
    configuring,
    setConfiguring,
    back,
    change,
    toggle,
    name,
    inspect,

    conflict,
    resolve,
    cancelResolution,
    preview,
    save,

    busy,
    error,

    initialError: first.error,
  };
}

/** 仅在查看历史时获取个人记录。删除成功后清除旧列表再查询。 */
export function useTrainingHistory() {
  const history = useResource(trainingHistory);
  /** 幂等键由删除确认窗口持有，失败重试不会产生第二次删除。 */
  async function remove(id: string, key: string) {
    await deleteRelease(id, key);
    history.retry();
  }
  return { ...history, remove };
}

/** 每次通过工作台会话访问发布版本，删除后禁止复用旧记录。 */
export function useRelease(id: string) {
  return useResource(
    useCallback((signal: AbortSignal) => trainingRelease(id, signal), [id]),
  );
}

/** 只有发布详情页按当前关联读取展示值。换绑后不复用旧响应或复制内容。 */
export function useReleaseKey(id?: string) {
  const resource = useResource(
    useCallback(
      (signal: AbortSignal) =>
        id ? displayBoundToken(id, signal) : Promise.resolve(undefined),
      [id],
    ),
  );
  const token = resource.value;
  return {
    name: token?.name,
    secret: token?.state === "visible" ? token.secret : undefined,
    state: token?.state,
    loading: Boolean(id && resource.loading),
    error: resource.error,
    retry: resource.retry,
  };
}
