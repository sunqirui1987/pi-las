/** 连接控制台数据集接口，区分可读来源和待写入目标。 */
import { jsonBody, jsonWrite, request, send } from "../shared/http";

/** 当前可预览的样本格式。 */
export type DatasetFormat = "LEROBOT_V3";

/** 目录引用只包含业务位置，不含地址或凭证。 */
export type DatasetLocation = {
  connection_id: string;
  bucket: string;
  prefix: string;
};

/** 待绑定记录没有位置；已有录制与结果目标均引用实际位置。 */
export type Dataset = {
  dataset_id: string;
  name: string;
  display_name?: string;
  location?: DatasetLocation;
  format: DatasetFormat;
  source: "KODO" | "TARGET" | "UNBOUND";
  episodes?: number;
  published_result?: boolean;
};

/** 选中的目录必须带上预检修订。 */
export type DirectoryBinding = {
  location: DatasetLocation;
  input_revision: string;
};

/** 未选目录时只提交名称和格式。 */
export type DirectoryImport = {
  name: string;
  format: DatasetFormat;
} & (DirectoryBinding | { location?: never; input_revision?: never });

/** 创建保存目标时由服务端分配独立目录。 */
export type DatasetTarget = {
  name: string;
  format: DatasetFormat;
  connection_id: string;
};

/** 录制换绑携带原位置和已校验的新位置，以拒绝覆盖其他成员的换绑。 */
export type DatasetEdit = {
  name: string;
  display_name: string;
  directory?: DirectoryBinding & { previous_location: DatasetLocation };
};

/** 校验通过后返回真实 Episode 数和目录修订。 */
export type DirectoryCheck = {
  format: DatasetFormat;
  episodes: number;
  cameras: number;
  exceeds_run_limit: boolean;
  input_revision: string;
};

/** 每页只返回当前层的子目录和下一页游标。 */
export type DirectoryPage = { prefixes: string[]; marker?: string };

/** 机位时间范围在原始视频分片内，单位为秒。 */
export type EpisodeCamera = {
  camera_key: string;
  from_seconds: number;
  to_seconds: number;
};

/** Episode 概要描述帧数、帧率和各机位片段。 */
export type Episode = {
  episode_index: number;
  length: number;
  fps: number;
  cameras: EpisodeCamera[];
  tasks?: string[];
};

/** 列表与视频共用样本修订，防止换绑后播放旧索引指向的录像。 */
export type PreviewSample = {
  sample_id: string;
  input_revision: string;
  episode: Episode;
};

/** 一页 Episode 概要，不下发轨迹正文、源地址或凭证。 */
export type DatasetPreview = {
  samples: PreviewSample[];
  issues: { key: string; reason: string }[];
  empty: boolean;
  page: number;
  total: number;
  page_size: number;
};

/** 构造共享数据集请求地址。 */
function endpoint() {
  return "/internal" + "/datasets";
}

/** 按中英文名称搜索共享数据集。 */
export function listDatasets(query: string, signal: AbortSignal) {
  const params = new URLSearchParams({ q: query });
  return request<{ items: Dataset[] }>(endpoint() + "?" + params, {
    signal,
  });
}

/** 读取当前会话允许选择的目录根。 */
export function listLocations(signal: AbortSignal) {
  return request<{ items: DatasetLocation[] }>(endpoint() + "/locations", {
    signal,
  });
}

/** 加载服务端已支持的格式选项。 */
export function listDatasetFormats(signal: AbortSignal) {
  return request<{ items: { value: DatasetFormat; label: string }[] }>(
    endpoint() + "/formats",
    { signal },
  );
}

/** 逐层列举当前授权源下的目录。 */
export function listDatasetDirectories(
  location: DatasetLocation,
  marker: string,
  signal: AbortSignal,
) {
  const params = new URLSearchParams({
    connection_id: location.connection_id,
    bucket: location.bucket,
    prefix: location.prefix,
    marker,
  });
  return request<DirectoryPage>(endpoint() + "/directories?" + params, {
    signal,
  });
}

/** 校验所选目录，无持久化副作用。 */
export function checkDatasetDirectory(
  location: DatasetLocation,
  format: DatasetFormat,
  signal: AbortSignal,
) {
  return request<DirectoryCheck>(endpoint() + "/directory-check", {
    ...jsonBody("POST", { location, format }),
    signal,
  });
}

/** 列出当前启用的正式结果区。 */
export function listResultLocations(signal: AbortSignal) {
  return request<{ items: DatasetLocation[] }>(
    endpoint() + "/result-locations",
    {
      signal,
    },
  );
}

/** 登记待写入目标，不向存储写对象。 */
export function createDatasetTarget(input: DatasetTarget, key: string) {
  return request<{ dataset_id: string }>(
    endpoint() + "/targets",
    jsonWrite("POST", key, input),
  );
}

/** 创建待绑定数据集或直接引用已校验的存储目录。 */
export function importDirectory(input: DirectoryImport, key: string) {
  return request<{ dataset_id: string }>(
    endpoint(),
    jsonWrite("POST", key, input),
  );
}

/** 绑定原数据集 ID，失败不新建记录或替换已绑定目录。 */
export function bindDatasetDirectory(
  id: string,
  input: DirectoryBinding,
  key: string,
) {
  return request<{ dataset_id: string }>(
    endpoint() + "/" + encodeURIComponent(id) + "/binding",
    jsonWrite("POST", key, input),
  );
}

/** 工作流运行与算子独立测试共用候选数据集的可读状态。 */
export function isReadableDataset(item: Dataset) {
  return item.source === "KODO";
}

/** 读取登记信息，不依赖 存储服务在线。 */
export function getDataset(id: string, signal: AbortSignal) {
  return request<Dataset>(endpoint() + "/" + encodeURIComponent(id), {
    signal,
  });
}

/** 原子保存登记名称和可选的录制换绑，接收可重放的回执。 */
export function updateDataset(id: string, input: DatasetEdit, key: string) {
  return request<{ dataset_id: string }>(
    endpoint() + "/" + encodeURIComponent(id),
    jsonWrite("PATCH", key, input),
  );
}

/** 只移除登记，服务端会保护已经被引用的数据集。 */
export function deleteDataset(id: string, key: string) {
  return request<{ dataset_id: string }>(
    endpoint() + "/" + encodeURIComponent(id),
    { method: "DELETE", headers: { "Idempotency-Key": key } },
  );
}

/** 独立读取最新的样本预览，失败不影响登记详情。 */
export function getDatasetPreview(
  id: string,
  page: number,
  signal: AbortSignal,
) {
  const query = new URLSearchParams({ page: String(page) });
  return request<DatasetPreview>(
    endpoint() + "/" + encodeURIComponent(id) + "/preview?" + query,
    { signal },
  );
}

/** 从同源接口读取单个相机片段；允许切换机位时取消下载。 */
export async function getDatasetVideo(
  id: string,
  sample: PreviewSample,
  cameraKey: string,
  signal: AbortSignal,
) {
  const query = new URLSearchParams({
    episode: String(sample.episode.episode_index),
    camera_key: cameraKey,
    input_revision: sample.input_revision,
  });
  const response = await send(
    endpoint() + "/" + encodeURIComponent(id) + "/preview/video?" + query,
    { signal },
  );
  return response.blob();
}
