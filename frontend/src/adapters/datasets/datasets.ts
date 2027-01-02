/** 连接控制台数据集接口。 */
import { jsonBody, jsonWrite, request, send } from "../shared/http";

/** 目录引用只包含业务位置，不含地址或凭证。 */
export type DatasetLocation = {
  connection_id: string;
  bucket: string;
  prefix: string;
};

/** 现场设备和带时区的采集起点，未提供时保持为空。 */
export type RecordingOrigin = { device?: string; recorded_at?: string };

/** 待绑定记录没有位置；已有录制引用实际位置。 */
export type Dataset = RecordingOrigin & {
  conversion?: {
    input_format: string;
    state: "QUEUED" | "RUNNING" | "FAILED" | "READY";
    attempts: number;
    failure?: string;
    revision: string;
  };
  preview_kind?: "containers" | "episodes";
  duration_ns?: number;
  dataset_id: string;
  name: string;
  display_name?: string;
  location?: DatasetLocation;
  source: "KODO" | "UNBOUND" | "CAPTURE" | "MULTIPLE";
  format?: string;
  episodes?: number;
  is_result?: boolean;
  result_directory?: string;
};

/** 选中的目录必须带上预检修订。 */
export type DirectoryBinding = {
  expected_format?: string;
  location: DatasetLocation;
  input_revision: string;
};

/** 云目录登记必须提交预检确认的位置和修订。 */
export type DirectoryImport = {
  origin?: RecordingOrigin;
  name: string;
} & DirectoryBinding;

/** 录制换绑携带原位置和已校验的新位置，以拒绝覆盖其他成员的换绑。 */
export type DatasetEdit = {
  origin?: RecordingOrigin;
  name: string;
  display_name: string;
  directory?: DirectoryBinding & { previous_location: DatasetLocation };
};

/** 校验通过后返回真实 Episode 数和目录修订。 */
export type DirectoryCheck = {
  detail?: string;
  recorded_at?: string;
  duration_ns?: number;
  format?: string;
  files?: number;
  episodes: number;
  cameras: number;
  input_revision: string;
};

/** 每页只返回当前层的子目录和下一页游标。 */
export type DirectoryPage = { prefixes: string[]; marker?: string };

/** 机位时间范围在原始视频分片内，单位为秒。 */
export type EpisodeCamera = {
  camera_key: string;
  depth_unit?: string;
  from_seconds: number;
  to_seconds: number;
};

/** 动作区间以当前 Episode 开头为零，单位为秒。 */
export type ActionSegment = {
  subtask?: string;
  subtask_start?: number;
  start: number;
  end: number;
  skill: string;
  description: string;
};

/** Episode 概要描述帧数、帧率、机位和源录制携带的动作标注。 */
export type Episode = {
  episode_index: number;
  length: number;
  fps: number;
  cameras: EpisodeCamera[];
  trajectory_window?: number;
  tasks?: string[];
  action_segments?: ActionSegment[];
};

/** 固定结果中单条工作流标注。 */
export type WorkflowAnnotation = {
  camera_key?: string;
  kind?: string;
  operator_id?: string;
  id: string;
  node: string;
  field: string;
  text: string;
};

/** 列表与视频共用样本修订，防止换绑后播放旧索引指向的录像。 */
export type PreviewSample = {
  primary_action?: string;
  timeline_cleared?: boolean;
  origin?: { dataset_id: string; source_key: string; episode: number };
  sample_id: string;
  input_revision: string;
  episode: Episode;
  annotations?: WorkflowAnnotation[];
};

/** 一页 Episode 概要，不下发轨迹正文、源地址或凭证。 */
export type DatasetPreview = {
  result_revision: string;
  format?: string;
  containers?: { name: string; size: number; detail: string }[];
  topics?: { name: string; type: string; encoding: string; samples: number }[];
  samples: PreviewSample[];
  empty: boolean;
  page: number;
  total: number;
  page_size: number;
};

/** 每个特征按元数据轴序排列，同一轴的所有帧连续存放。 */
export type TrajectoryFeature = {
  units?: string[];
  key: string;
  names: string[];
  values: number[][];
};

/** 窗口中的时间戳是相对 Episode 起点的秒数。 */
export type EpisodeTrajectory = {
  first_index?: number;
  task_indices?: number[];
  tasks?: Record<number, string>;
  robot_type?: string;
  feature_specs?: Record<string, { dtype: string; shape: number[] | null }>;
  frame_annotations?: Record<string, Record<number, number>>;
  language_events?: Record<
    number,
    {
      role: string;
      content?: string;
      style?: string;
      camera?: string;
      tool_calls?: string[];
    }[]
  >;
  scores?: Record<number, Record<string, Record<string, number>>>;
  start: number;
  timestamps: number[];
  features: TrajectoryFeature[];
};

/** 只发出当前登记和修订下的帧请求，服务端解析实际 Parquet 路径。 */
export function getEpisodeTrajectory(
  id: string,
  sample: PreviewSample,
  start: number,
  signal: AbortSignal,
) {
  const query = new URLSearchParams({
    episode: String(sample.episode.episode_index),
    input_revision: sample.input_revision,
    start: String(start),
  });
  return request<EpisodeTrajectory>(
    endpoint() + "/" + encodeURIComponent(id) + "/preview/trajectory?" + query,
    { signal },
  );
}

/** 构造共享数据集请求地址。 */
function endpoint() {
  return "/internal" + "/datasets";
}

/** 按中英文名称搜索共享数据集。 */
export function listDatasets(
  query: string,
  signal: AbortSignal,
  after = "",
  kind = "all",
) {
  const params = new URLSearchParams({ q: query });
  if (after) {
    params.set("after", after);
  }
  if (kind !== "all") {
    params.set("kind", kind);
  }
  return request<{ items: Dataset[]; next?: string; pending?: boolean }>(
    endpoint() + "?" + params,
    {
      signal,
    },
  );
}

/** 读取当前会话允许选择的目录根。 */
export function listLocations(signal: AbortSignal) {
  return request<{ items: DatasetLocation[] }>(endpoint() + "/locations", {
    signal,
  });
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
  signal: AbortSignal,
) {
  return request<DirectoryCheck>(endpoint() + "/directory-check", {
    ...jsonBody("POST", { location }),
    signal,
  });
}

/** 引用已校验的存储目录创建数据集。 */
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

/** 工作流只消费已就绪的标准目录，拒绝仍在转换的容器。 */
export function isReadableDataset(item: Dataset) {
  return (
    item.source !== "UNBOUND" &&
    item.preview_kind !== "containers" &&
    (!item.conversion || item.conversion.state === "READY")
  );
}

/** 以当前失败的源修订请求重新转换，保留请求幂等键。 */
export function retryConversion(id: string, revision: string, key: string) {
  return request<{ dataset_id: string }>(
    endpoint() + "/" + encodeURIComponent(id) + "/conversion/retry",
    jsonWrite("POST", key, { revision }),
  );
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

/** 只移除登记，不写入录制源。 */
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

/** 直链只存在当前播放器中，起止位置是分片内的绝对秒数。 */
export type PlaybackLink = {
  play_url: string;
  expires_at: number;
  from_seconds: number;
  to_seconds: number;
};

/** 普通录制只读取播放信息，托管文件由网关校验摘要后提供正文。 */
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
  if (response.headers.get("content-type")?.split(";")[0] === "video/mp4") {
    return response.blob();
  }
  const link: PlaybackLink = await response.json();
  const camera = sample.episode.cameras.find(
    (entry) => entry.camera_key === cameraKey,
  );
  if (
    !camera ||
    link.from_seconds !== camera.from_seconds ||
    link.to_seconds !== camera.to_seconds ||
    !Number.isFinite(link.expires_at) ||
    !/^https?:\/\//.test(link.play_url)
  ) {
    throw new Error("视频播放信息无效，请刷新录制列表。");
  }
  if (
    window.location.protocol === "https:" &&
    link.play_url.startsWith("http:")
  ) {
    throw new Error(
      "当前工作台使用 HTTPS，无法直接播放 HTTP 视频。请使用 HTTP 工作台或 HTTPS 下载地址。",
    );
  }
  return link;
}

/** 每项校对只修改原 Episode 下的一个输出，不信任客户端提供的新字段。 */
export type Correction = {
  input_revision?: string;
  episode: number;
  id: string;
  text?: string;
  remove?: boolean;
};

/** 只有全部对象读回校验通过才返回的交付记录。 */
export type Delivery = {
  bucket: string;
  prefix: string;
  files: number;
  bytes: number;
  reused: number;
};

/** 按预览修订更新当前数据集，使用同一批草稿的幂等键。 */
export function saveReview(
  id: string,
  revision: string,
  changes: Correction[],
  key: string,
) {
  return request<{ dataset_id: string }>(
    endpoint() + "/" + encodeURIComponent(id) + "/reviews",
    jsonWrite("POST", key, { result_revision: revision, changes }),
  );
}

/** 读取已授权的独立结果根。 */
export function resultTargets(signal: AbortSignal) {
  return request<{ items: DatasetLocation[] }>(endpoint() + "/result-targets", {
    signal,
  });
}

/** 按不可变结果 ID 写入唯一目录，重入核对已完成内容。 */
export function deliverResult(id: string, connection_id: string) {
  return request<Delivery>(
    endpoint() + "/" + encodeURIComponent(id) + "/export",
    jsonBody("PUT", { connection_id }),
  );
}

/** 汇总全量结果的标注覆盖和空输出位置。 */
export function resultQuality(id: string, signal: AbortSignal) {
  return request<{
    total: number;
    annotated: number;
    actions: number;
    inspect: number[];
  }>(endpoint() + "/" + encodeURIComponent(id) + "/quality", { signal });
}

/** 按仍有效的工作台登记下载原件，不能通过此入口访问个人记录。 */
export function datasetDownloadURL(id: string) {
  return "/internal/datasets/" + encodeURIComponent(id) + "/download";
}

/** 深度播放器只传结果内的标注标识，不能指定外部媒体地址。 */
export async function getDepthVideo(
  id: string,
  sample: PreviewSample,
  annotation: string,
  signal: AbortSignal,
) {
  const query = new URLSearchParams({
    episode: String(sample.episode.episode_index),
    input_revision: sample.input_revision,
    annotation,
  });
  const response = await send(
    endpoint() + "/" + encodeURIComponent(id) + "/preview/depth?" + query,
    { signal },
  );
  return response.blob();
}
