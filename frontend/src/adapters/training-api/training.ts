/** 仅访问同源接入计划，SDK 为无凭证的静态发行包。 */
import { jsonBody, jsonWrite, request } from "../shared/http";

const root = "/internal/training";
export const sdkVersion = "0.6.0";
export const wheel = "pilas_dataset-" + sdkVersion + "-py3-none-any.whl";
export const sdkURL = "/sdk/" + wheel;

/** 模板决定预检、数据字段映射及接入示例。 */
export type Template = "python" | "pi07" | "lingbot";

/** 有序输入和按完整示范预留的验证比例。 */
export type Selection = {
  timeline_choices?: Record<string, string>;
  name: string;
  dataset_ids: string[];
  template: Template;
  horizon: number;
  validation_percent: number;
};

/** 预检和已保存版本共用同一份输出序号与轴声明。 */
export type TrainingSource = {
  dataset_id: string;
  alias: string;
  display_name: string;
  is_result: boolean;
  revision: string;
  bytes: number;
  lengths: number[];
  groups?: number[];
  export_issues?: string[];
  excluded: number[];
  train: number[];
  validation: number[];
  profile: {
    robot: string;
    fps: number;
    cameras: string[];
    state: string[] | null;
    action: string[] | null;
  };
};

/** 同一批原始示范共用的全部数据集别名，一条示范只计入一组。 */
export type Overlap = {
  aliases: string[];
  count: number;
};

/** 预检不分配计划编号，发布后按编号获取固定版本。 */
export type Plan = {
  api_key_id?: string;
  version: number;
  validation_percent: number;
  name: string;
  quality: {
    total: number;
    frames: number;
    subtask_frames: number;
    review_required: number;
    removed: number;
    camera: number;
    state: number;
    action: number;
    annotated: number;
    timeline: number;
    score: number;
    confidence: number | null;
    assessed: number;
  };
  plan_id?: string;
  created_at: string;
  template: Template;
  horizon: number;
  revision: string;
  issues: string[];
  overlaps?: Overlap[];
  timeline_conflicts?: {
    sample_id: string;
    options: {
      alias: string;
      position: number;
      steps: number;
      cleared: boolean;
    }[];
  }[];
  timeline_choices?: Record<string, string>;
  sources: TrainingSource[];
};

/** 核对就绪输入和模板特征。 */
export function inspectTraining(selection: Selection, signal: AbortSignal) {
  return request<Plan>(root + "/preview", {
    ...jsonBody("POST", selection),
    signal,
  });
}

/** 固定用户确认的预检版本，网络失败重用原键。 */
export function saveTraining(
  selection: Selection,
  revision: string,
  key: string,
  merge: boolean,
) {
  return request<Plan>(
    root + "/plans",
    jsonWrite("POST", key, { ...selection, revision, merge }),
  );
}

/** 列出原发起人最近保存的计划。 */
export function trainingHistory(signal: AbortSignal) {
  return request<Plan[]>(root + "/plans", { signal });
}

/** 删除发布及读取授权，不调用数据集删除接口。 */
export function deleteRelease(id: string, key: string) {
  return request<boolean>(root + "/plans/" + encodeURIComponent(id), {
    method: "DELETE",
    headers: { "Idempotency-Key": key },
  });
}

/** 绑定现有工作台 Key，空编号只解除该版本的关联。 */
export function bindKey(id: string, key: string, keyID: string) {
  return request<boolean>(
    root + "/plans/" + encodeURIComponent(id) + "/key",
    jsonWrite("POST", key, { api_key_id: keyID }),
  );
}

/** 刷新接入页时单独读取本人发布，不能用最近的其他版本替代。 */
export function trainingRelease(id: string, signal: AbortSignal) {
  return request<Plan>(root + "/plans/" + encodeURIComponent(id), { signal });
}
