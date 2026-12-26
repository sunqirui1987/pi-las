/** 定义录制目录交互依赖的能力，控制台协议由现有适配器处理。 */
import {
  checkDatasetDirectory,
  listDatasetDirectories,
  listLocations,
  type DatasetFormat,
  type DatasetLocation,
  type DirectoryCheck,
  type DirectoryPage,
} from "../../adapters/datasets/datasets";

/** 只提供授权范围内的目录浏览和只读校验；不登记或修改数据集。 */
export interface RecordingDirectorySource {
  /** 读取当前有权浏览的源目录，表单关闭时可取消请求。 */
  listRoots(signal: AbortSignal): Promise<{ items: DatasetLocation[] }>;
  /** 在已授权位置读取一页直接子目录；空游标表示从首屏开始，可取消请求。 */
  listChildren(
    location: DatasetLocation,
    marker: string,
    signal: AbortSignal,
  ): Promise<DirectoryPage>;
  /** 校验指定格式的录制目录并返回可供绑定的预检修订，不创建登记。 */
  check(
    location: DatasetLocation,
    format: DatasetFormat,
    signal: AbortSignal,
  ): Promise<DirectoryCheck>;
}

/** 目录读取或校验的展示状态；重试必须重新请求同一位置。 */
export interface DirectoryReadState<T> {
  loading: boolean;
  error?: string;
  value?: T;
  /** 重新请求当前目录的同一操作，不改变所选来源或提交表单。 */
  retry: () => void;
}

/** 将录制目录能力装配到当前控制台的 HTTP 适配器。 */
export const consoleRecordingSource: RecordingDirectorySource = {
  listRoots: listLocations,
  listChildren: listDatasetDirectories,
  check: checkDatasetDirectory,
};

/** 确认位置仍在同一连接、空间及授权根下；最终授权由服务端复核。 */
export function containsDirectory(
  root: DatasetLocation,
  location: DatasetLocation,
) {
  return (
    root.connection_id === location.connection_id &&
    root.bucket === location.bucket &&
    location.prefix.startsWith(root.prefix)
  );
}

/** 同一个位置必须匹配连接、空间和完整对象前缀。 */
export function sameDirectory(left: DatasetLocation, right: DatasetLocation) {
  return left.prefix === right.prefix && containsDirectory(left, right);
}

/** 只补末尾斜线，保留对象键；完整前缀按 UTF-8 计算字节数。 */
export function parseRelativeDirectory(root: DatasetLocation, value: string) {
  const path = value.endsWith("/") ? value.slice(0, -1) : value;
  const invalid =
    !path ||
    /^\w[\w+.-]*:\/\//.test(path) ||
    /[\\\p{Cc}]/u.test(path) ||
    path.split("/").some((part) => !part || part === "." || part === "..");
  const prefix = root.prefix + path + "/";
  if (invalid || new TextEncoder().encode(prefix).length > 1024)
    return undefined;
  return { ...root, prefix };
}
