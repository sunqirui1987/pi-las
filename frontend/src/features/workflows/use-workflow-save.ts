/** 串行保存当前画布，运行前可等待指定内容取得服务端修订。 */
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../../adapters/shared/http";
import {
  saveFlow,
  type Graph,
  type Workflow,
} from "../../adapters/workflows/workflows";

/** 顶栏展示的保存状态。 */
export type SaveStatus = "saved" | "pending" | "saving" | "failed" | "conflict";

/** 可持久化的编辑内容，不包含选区和视口。 */
type Contents = { name: string; graph: Graph };

/** 将当前编辑与最后确认的内容比较。 */
function sameContents(a: Contents, b: Contents) {
  return (
    a.name === b.name && JSON.stringify(a.graph) === JSON.stringify(b.graph)
  );
}

/** 自动保存和立即保存共用在途请求，以最新确认的修订继续写入。 */
export function useWorkflowSave(initial: Workflow, name: string, graph: Graph) {
  const { workflow_id: id } = initial;
  const [saved, setSaved] = useState(initial);
  const confirmed = useRef(initial);
  const inFlight = useRef<Promise<boolean> | null>(null);
  const blocked = useRef(false);
  const [conflict, setConflict] = useState(false);
  const [writing, setWriting] = useState(false);
  const [failure, setFailure] = useState<Contents & { message: string }>();
  const title = name.trim();
  const dirty = !sameContents({ name: title, graph }, saved);
  const currentFailure =
    failure && sameContents({ name: title, graph }, failure);
  let status: SaveStatus = "saved";
  if (conflict) {
    status = "conflict";
  } else if (writing) {
    status = "saving";
  } else if (currentFailure) {
    status = "failed";
  } else if (dirty) {
    status = "pending";
  }

  /** 先等早前写入完成，再保证调用时的画布已保存；失败不返回运行修订。 */
  const flush = useCallback(async () => {
    const contents = { name: title, graph };
    if (!title) {
      setFailure({ ...contents, message: "请填写工作流名称。" });
      return;
    }
    while (!blocked.current) {
      const pending = inFlight.current;
      if (pending) {
        if (!(await pending)) {
          return;
        }
        continue;
      }
      if (sameContents(contents, confirmed.current)) {
        return confirmed.current.revision;
      }
      setWriting(true);
      setFailure(undefined);
      const save = saveFlow(id, title, confirmed.current.revision, graph)
        .then((next) => {
          // 保留提交时的画布表示，避免服务端规范化后触发重复保存。
          const item = { ...next, ...contents };
          confirmed.current = item;
          setSaved(item);
          return true;
        })
        .catch((error: unknown) => {
          if (error instanceof ApiError && error.status === 409) {
            blocked.current = true;
            setConflict(true);
          } else {
            const message =
              error instanceof Error ? error.message : "保存失败，请重试。";
            setFailure({ ...contents, message });
          }
          return false;
        })
        .finally(() => {
          inFlight.current = null;
          setWriting(false);
        });
      inFlight.current = save;
      if (!(await save)) {
        return;
      }
    }
  }, [graph, id, title]);

  useEffect(() => {
    if (status !== "pending" || !title) {
      return;
    }
    const timer = window.setTimeout(() => void flush(), 450);
    return () => window.clearTimeout(timer);
  }, [flush, status, title]);

  useEffect(() => {
    if (!dirty && !writing) {
      return;
    }
    /** 关闭或刷新前提示还有未保存的编辑。 */
    function warnBeforeUnload(event: BeforeUnloadEvent) {
      event.preventDefault();
    }
    window.addEventListener("beforeunload", warnBeforeUnload);
    return () => window.removeEventListener("beforeunload", warnBeforeUnload);
  }, [dirty, writing]);

  return {
    flush,
    revision: saved.revision,
    status,
    writing,
    unsaved: dirty || writing,
    error: currentFailure ? failure.message : "",
  };
}
