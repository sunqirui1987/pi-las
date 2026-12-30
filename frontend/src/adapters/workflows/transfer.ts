/** 控制台工作流文件传输。文件正文按 UTF-8 文本传递，避免浏览器改变固定参数中的大整数。 */
import { jsonBody, request } from "../shared/http";
import type { WorkflowSummary } from "./workflows";

/** 以从 1 开始的文件内序号区分同名画布。 */
export type ImportChoice = { number: number; name: string };
/** 校验结果只含结构摘要与问题，运行依赖在选择数据集后检查。 */
export type ImportPreview = ImportChoice & {
  inputs: number;
  operators: number;
  draft?: string;
  problem?: string;
  check_source?: boolean;
};
/** 固定值与文件来自同一次读取，用户确认后无需再请求最新修订。 */
export type ExportFile = {
  content: string;
  names: string[];
  values: { workflow: string; node: string; target: string; value: string }[];
};

/** 读取前先限制总量，非法 UTF-8 不用替代字符修复。 */
export async function readWorkflowFiles(files: File[]) {
  if (
    files.length < 1 ||
    files.length > 20 ||
    files.reduce((total, file) => total + file.size, 0) > 4 * 1024 * 1024
  ) {
    throw new Error("每次可选 1 至 20 个 JSON 文件，总量不超过 4 MiB。");
  }
  const texts: string[] = [];
  for (const file of files) {
    try {
      texts.push(
        new TextDecoder("utf-8", { fatal: true }).decode(
          await file.arrayBuffer(),
        ),
      );
    } catch {
      throw new Error(
        "无法读取「" + file.name + "」，请检查文件权限和 UTF-8 编码。",
      );
    }
  }
  return texts;
}

/** 按上传顺序校验，未确认之前不创建任何定义。 */
export function previewWorkflows(files: string[]) {
  return request<{ items: ImportPreview[] }>(
    "/internal/workflows/import/preview",
    jsonBody("POST", { files }),
  );
}

/** 每次显式提交新建独立副本，禁止隐式重试。 */
export function importWorkflows(files: string[], selection: ImportChoice[]) {
  return request<{ items: WorkflowSummary[] }>(
    "/internal/workflows/import",
    jsonBody("POST", { files, selection }),
  );
}

/** 只取最后保存的画布和明文参数摘要。 */
export function exportWorkflows(ids: string[]) {
  return request<ExportFile>(
    "/internal/workflows/export",
    jsonBody("POST", { ids }),
  );
}

/** 把已经核对的文件原文交给浏览器下载，下载启动后释放临时地址。 */
export function downloadWorkflows(file: ExportFile) {
  const link = document.createElement("a");
  const name =
    file.names.length === 1 ? file.names[0] : "工作流合集-" + file.names.length;
  link.download = name.replace(/[\\/:*?"<>|\s]+/g, "_") + ".json";
  const url = URL.createObjectURL(
    new Blob([file.content], { type: "application/json;charset=utf-8" }),
  );
  try {
    link.href = url;
    link.click();
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}
