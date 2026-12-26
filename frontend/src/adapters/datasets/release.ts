/** 快速交付的控制台协议，浏览器不接触存储凭证或签名地址。 */
import { request, send, jsonWrite } from "../shared/http";

/** 交付工作流的服务端检查点。 */
export type Stage =
  | "SOURCE"
  | "SDK"
  | "NORMALIZE"
  | "QUALITY"
  | "MASK"
  | "FEATURES"
  | "ACCEPT"
  | "REVIEW"
  | "VERIFY"
  | "STORE";

/** 跟随修订的派生证据，不包含原视频地址。 */
export type Candidate = {
  index: number;
  frames: number;
  brightness: number;
  action_rms: number;
  eligible: boolean;
  camera: string;
  images: { frame: number; jpeg: string }[];
};
/** 每次操作仅对当前批次生效。 */
export type Review = {
  revision: string;
  action: "REVIEW";
  decisions: ("ACCEPT" | "REJECT")[];
};
/** 报告只随验证成功的交付物一起返回。 */
export type Release = {
  status:
    | "NONE"
    | "QUEUED"
    | "RUNNING"
    | "FAILED"
    | "READY"
    | "FROZEN"
    | "REVIEW"
    | "REJECTED";
  revision?: string;
  candidate?: Candidate[];
  plan?: {
    workflow_id?: string;
    version?: number;
    faces: boolean;
    human: boolean;
    min_frames: number;
    min_brightness: number;
    max_rms: number | null;
  };
  stage: Stage | "";
  sha256?: string;
  frozen_at?: string;
  report?: {
    excluded: number;
    recipe: string;
    sdk: string;
    cameras: number;
    episodes: {
      source_index: number;
      decision: "AUTO" | "HUMAN";
      index: number;
      frames: number;
      brightness: number;
      action_rms: number;
    }[];
  };
};

/** 定位账号内单个数据集的唯一交付版本。 */
function endpoint(id: string) {
  return "/internal/datasets/" + encodeURIComponent(id) + "/release";
}

/** 只读轮询，不重启工作流。 */
export function readRelease(id: string, signal: AbortSignal) {
  return request<Release>(endpoint(id), { signal });
}

/** 验收绑定当前修订，不复用冻结请求键。 */
export function reviewRelease(id: string, form: Review, key: string) {
  return request<{ dataset_id: string }>(
    endpoint(id) + "/review",
    jsonWrite("POST", key, form),
  );
}

/** 提交当前看到的摘要，防止误冻另一份交付包。 */
export function freezeRelease(id: string, sha256: string, key: string) {
  return request<{ dataset_id: string }>(
    endpoint(id) + "/freeze",
    jsonWrite("POST", key, { sha256 }),
  );
}

/** 失败时沿用共享的错误映射，不把错误 JSON 当数据集下载。 */
export async function downloadRelease(id: string) {
  const response = await send(endpoint(id) + "/download");
  return response.blob();
}
