/** 批次回执只在当前控制台成员范围内读取，文件由网关直接写入对象存储。 */
import { jsonWrite, request } from "../shared/http";
import type { DatasetLocation } from "./datasets";

const path = "/internal/dataset-batches";

/** 一个父目录下每个直接子目录单独处理，选填固定工作流版本和导出位置。 */
export type BatchRequest = {
  name: string;
  root: DatasetLocation;
  workflow_id?: string;
  revision?: number;
  target_id?: string;
};

/** 汇总在后台增量维护，扫描结束前分区总数仍可能增加。 */
export type BatchSummary = {
  batch_id: string;
  name: string;
  scanned: boolean;
  scan_failure?: string;
  total: number;
  completed: number;
  failed: number;
  bytes: number;
  episodes: number;
};

/** 每个分区仅返回已落库的阶段和引用。 */
export type BatchPage = BatchSummary & {
  next?: number;
  items: {
    position: number;
    folder?: string;
    phase: "IMPORT" | "CONVERT" | "SUBMIT" | "POLL" | "EXPORT" | "DONE";
    failure?: string;
    dataset_id?: string;
    result_id?: string;
    run_id?: string;
  }[];
};

/** 读取本人最近提交的批次。 */
export function listBatches(signal: AbortSignal) {
  return request<BatchSummary[]>(path, { signal });
}

/** 从指定分区位置之后读取一个页面。 */
export function getBatch(
  id: string,
  after: number,
  failedOnly: boolean,
  signal: AbortSignal,
) {
  return request<BatchPage>(
    path +
      "/" +
      encodeURIComponent(id) +
      "?after=" +
      after +
      (failedOnly ? "&failed=1" : ""),
    { signal },
  );
}

/** 同一提交意图在失败重试时沿用原键。 */
export function createBatch(input: BatchRequest, key: string) {
  return request<BatchSummary>(path, jsonWrite("POST", key, input));
}

/** 仅恢复指定失败分区的原检查点。 */
export function retryPartition(id: string, position: number, key: string) {
  return request<object>(
    path + "/" + encodeURIComponent(id) + "/retry",
    jsonWrite("POST", key, { position }),
  );
}
