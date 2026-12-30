/** 仅识别算子契约中的输入地址，通过 JSON 原文位置编辑，保留标注数字精度和排版。 */
import {
  findNodeAtLocation,
  parseTree,
  type Node,
  type ParseError,
} from "jsonc-parser";

/** 字符偏移只对生成该字段时的草稿有效。 */
export type MediaField = {
  path: string;
  label: string;
  accept: string;
  value: string;
  offset: number;
  length: number;
};

const videos = ".mp4,.mov,.webm";

/** 分别识别单路、双路、预检和标注资产。无效草稿仍允许在 JSON 编辑区修复。 */
export function testMediaFields(draft: string) {
  const fields: MediaField[] = [];
  if (draft.length > 512 * 1024) {
    return fields;
  }
  const errors: ParseError[] = [];
  let root: Node | undefined;
  try {
    root = parseTree(draft, errors, { disallowComments: true });
  } catch {
    // 超深嵌套可能超过解析器的调用栈，不能凭部分结果定位地址。
    return fields;
  }
  if (errors.length || root?.type !== "object") {
    return fields;
  }

  /** 只允许替换现有字符串，不创建额外的业务字段。 */
  function add(
    node: Node | undefined,
    path: string,
    label: string,
    accept = videos,
  ) {
    if (node?.type !== "string") {
      return;
    }
    fields.push({
      path,
      label,
      accept,
      value: node.value,
      offset: node.offset,
      length: node.length,
    });
  }

  const video = findNodeAtLocation(root, ["video_url"]);
  if (video?.type === "array") {
    video.children?.forEach((child, index) => {
      add(
        child,
        "video_url[" + index + "]",
        index === 0 ? "左目视频" : "右目视频",
      );
    });
  } else {
    add(video, "video_url", "视频地址");
  }
  add(findNodeAtLocation(root, ["url"]), "url", "视频地址");
  const inputs = findNodeAtLocation(root, ["inputs"]);
  if (inputs?.type === "array") {
    inputs.children?.forEach((input, index) => {
      const prefix = "inputs[" + index + "].";
      const mcap = findNodeAtLocation(input, ["format"])?.value === "mcap";
      add(
        findNodeAtLocation(input, ["video_uri"]),
        prefix + "video_uri",
        mcap ? "MCAP 文件" : "视频地址",
        mcap ? ".mcap" : videos,
      );
      add(
        findNodeAtLocation(input, ["imu_uri"]),
        prefix + "imu_uri",
        "IMU 数据",
        ".csv",
      );
    });
  }
  const assets = findNodeAtLocation(root, ["assets"]);
  if (assets?.type === "array") {
    assets.children?.forEach((asset, index) => {
      add(
        findNodeAtLocation(asset, ["uri"]),
        "assets[" + index + "].uri",
        "视频素材",
      );
    });
  }
  return fields;
}

/** 只替换指定值，相同地址出现在其他位置时保持原样。 */
export function replaceMediaAddress(
  draft: string,
  field: MediaField,
  value: string,
) {
  return (
    draft.slice(0, field.offset) +
    JSON.stringify(value) +
    draft.slice(field.offset + field.length)
  );
}
