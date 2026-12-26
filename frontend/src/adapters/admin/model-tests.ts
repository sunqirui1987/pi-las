/** 模型测试适配器只通过控制台网关传送样本标识及查看安全结果。 */
import type { DatasetFormat, DatasetPreview } from "../datasets/datasets";
import { operatorVersionPath, type Operator } from "../operators/catalog";
import { jsonWrite, request } from "../shared/http";

/** 管理详情额外返回该固定版本的测试资格。 */
export interface RegisteredOperator {
  operator: Operator;
  test_eligible: boolean;
  model_id?: string;
}

/** 已验证的隔离结果可直接作为下一次测试的输入。 */
export interface ModelTestOutput {
  dataset_id: string;
  snapshot_id: string;
  format: DatasetFormat;
  episode_count: number;
}

/** 写回完成后才返回结果数据集引用；上游事件不会传到浏览器。 */
export interface ModelTest {
  test_id: string;
  status: "QUEUED" | "RUNNING" | "WRITING" | "SUCCEEDED" | "FAILED";
  selection: ModelTestSelection;
  label?: "success" | "failure" | "unknown";
  output?: ModelTestOutput;
  error?: { code: string; message: string };
}

/** 从版本详情链接提取测试 ID；不接受重复参数或任意路径。 */
export function modelTestFromQuery(test: string | string[] | undefined) {
  if (typeof test === "string" && /^mt_[a-f0-9]{32}$/.test(test)) {
    return test;
  }
  return undefined;
}

/** 生成精确版本的管理员协议入口。 */
function registeredPath(id: string, version: string) {
  return "/internal/admin" + operatorVersionPath(id, version);
}

/** 读取登记版本的安全声明和测试资格。 */
export function getRegisteredOperator(
  id: string,
  version: string,
  signal: AbortSignal,
) {
  return request<RegisteredOperator>(registeredPath(id, version), { signal });
}

/** 固定一次外发确认所选择的数据集、样本修订、相机和结果区。 */
export interface ModelTestSelection {
  dataset_id: string;
  sample_id: string;
  input_revision: string;
  camera_key: string;
  target_connection_id: string;
}

/** 为数据集测试提交明确外发确认；重复请求可复用同一个幂等键。 */
export function submitModelTest(
  id: string,
  version: string,
  selection: ModelTestSelection,
  key: string,
) {
  return request<ModelTest>(
    registeredPath(id, version) + "/tests",
    jsonWrite("POST", key, {
      ...selection,
      confirm_external: true,
    }),
  );
}

/** 轮询已受理的测试；读取失败不会触发重发。 */
export function getModelTest(
  id: string,
  version: string,
  testId: string,
  signal: AbortSignal,
) {
  return request<ModelTest>(
    registeredPath(id, version) + "/tests/" + encodeURIComponent(testId),
    { signal },
  );
}

/** 测试选择器只接收经后端授权的登记源或校验通过的隔离结果。 */
export interface ModelTestSource {
  dataset_id: string;
  name: string;
  isolated: boolean;
}

const sourcePath = "/internal/admin/operator-test-sources";

/** 读取当前管理员的可测试数据集。 */
export function listModelTestSources(signal: AbortSignal) {
  return request<{ items: ModelTestSource[] }>(sourcePath, { signal });
}

/** 在测试授权下预览一个真实数据集，包含隔离结果的固定修订。 */
export function getModelTestPreview(id: string, signal: AbortSignal) {
  return request<DatasetPreview>(sourcePath + "/" + encodeURIComponent(id), {
    signal,
  });
}
