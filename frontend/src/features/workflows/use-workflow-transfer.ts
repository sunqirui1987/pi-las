/** 目录文件操作与画布编辑、运行分离。只在明确确认后下载或批量写入。 */
import { useState } from "react";
import { ApiError } from "../../adapters/shared/http";
import {
  downloadWorkflows,
  exportWorkflows,
  importWorkflows,
  previewWorkflows,
  readWorkflowFiles,
  type ExportFile,
  type ImportPreview,
} from "../../adapters/workflows/transfer";
import { useTask } from "../shared/use-task";

/** 序号与原文件保持一致，名称和勾选状态可独立编辑。 */
export type ImportRow = ImportPreview & { selected: boolean };
/** 同名建议不覆盖已有工作流，后缀计入名称的 80 字限制。 */
function suggestName(name: string, used: Set<string>) {
  let result = name;
  let copy = 1;
  while (used.has(result)) {
    const suffix = copy === 1 ? "（副本）" : "（副本 " + copy + "）";
    result =
      Array.from(name)
        .slice(0, 80 - suffix.length)
        .join("") + suffix;
    copy++;
  }
  used.add(result);
  return result;
}

/** 文件读入、预览、提交共用忙碌状态。提交响应丢失时刷新目录，禁止原地重复写入。 */
export function useWorkflowTransfer(
  existing: string[],
  onCreated: (ids: string[]) => void,
) {
  const task = useTask();
  const [selected, setSelected] = useState<string[]>();
  const [exportIDs, setExportIDs] = useState<string[]>();
  const [output, setOutput] = useState<ExportFile>();
  const [importing, setImporting] = useState(false);
  const [files, setFiles] = useState<string[]>([]);
  const [rows, setRows] = useState<ImportRow[]>([]);
  const [uncertain, setUncertain] = useState(false);
  const chosen = rows.filter((row) => row.selected);

  /** 勾选顺序也是导出顺序，搜索不会丢掉已选项。 */
  function toggle(id: string) {
    setSelected((previous) => {
      if (!previous) {
        return previous;
      }
      if (previous.includes(id)) {
        return previous.filter((item) => item !== id);
      }
      if (previous.length === 20) {
        return previous;
      }
      return [...previous, id];
    });
  }

  /** 退出预览释放明文参数，取消下载时保留批量选择。 */
  function close() {
    if (task.busy) {
      return;
    }
    setOutput(undefined);
    setExportIDs(undefined);
    setImporting(false);
    setRows([]);
    setFiles([]);
    setUncertain(false);
    task.clearError();
  }

  /** 卡片菜单与多选共用下载确认。 */
  function prepareExport(ids: string[]) {
    if (task.busy) {
      return;
    }
    setExportIDs(ids);
    void task.run(async () => {
      setOutput(await exportWorkflows(ids));
    });
  }

  /** 下载只消费原预览文件，不重新取可能已被其他成员修改的版本。 */
  function download() {
    if (!output) {
      return;
    }
    downloadWorkflows(output);
    close();
    setSelected(undefined);
  }

  /** 换文件时清空旧预览，避免读失败后误提交之前的内容。 */
  function preview(input: File[]) {
    if (task.busy || !input.length) {
      return;
    }
    setRows([]);
    setFiles([]);
    setImporting(true);
    void task.run(async () => {
      const contents = await readWorkflowFiles(input);
      const { items } = await previewWorkflows(contents);
      const used = new Set(existing);
      setRows(
        items.map((item) => ({
          ...item,
          selected: !item.problem,
          name: item.problem ? item.name : suggestName(item.name, used),
        })),
      );
      setFiles(contents);
    });
  }

  /** 未通过校验的画布只能查看问题。 */
  function edit(
    number: number,
    change: Partial<Pick<ImportRow, "name" | "selected">>,
  ) {
    setRows((current) =>
      current.map((row) =>
        row.number === number && !row.problem ? { ...row, ...change } : row,
      ),
    );
  }

  /** 仅提交选中行的序号和新名称，原文件留给服务端再次校验。 */
  function submit() {
    if (task.busy || uncertain || !chosen.length) {
      return;
    }
    void task.run(async () => {
      try {
        const result = await importWorkflows(
          files,
          chosen.map(({ number, name }) => ({ number, name: name.trim() })),
        );
        onCreated(result.items.map((item) => item.workflow_id));
        setRows([]);
        setFiles([]);
        setImporting(false);
      } catch (error) {
        if (
          error instanceof ApiError &&
          (error.status < 500 || error.problem.code === "IMPORT_ROLLED_BACK")
        ) {
          throw error;
        }
        setUncertain(true);
        onCreated([]);
        throw new Error(
          "未能确认创建结果，已刷新目录。请先核对工作流列表，再决定是否重新导入。",
        );
      }
    });
  }

  return {
    selected,
    setSelected,
    toggle,
    exportIDs,
    prepareExport,
    output,
    download,
    importing,
    preview,
    rows,
    edit,
    submit,
    close,
    uncertain,
    count: chosen.length,
    valid:
      chosen.length > 0 &&
      chosen.every(
        (row) => row.name.trim() && Array.from(row.name.trim()).length <= 80,
      ),
    error: task.error,
    busy: task.busy,
  };
}
