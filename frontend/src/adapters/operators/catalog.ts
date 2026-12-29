/** 读取工作台算子目录和后端声明的示例，不访问模型服务。 */
import { request } from "../shared/http";

/** 广场卡片使用的公开信息。 */
export interface OperatorSummary {
  operator_id: string;
  name: string;
  description: string;
  category: string;
  icon?: string;
}

/** 字段说明用于阅读文档，运行规则由算子自己校验。 */
export interface OperatorParameter {
  name: string;
  type: string;
  required?: boolean;
  format?: "tos_directory";
  description: string;
}

/** 算子可选择控制台已有的报告组件，未指定时保留通用 JSON 视图。 */
export type ResultView = "privacy" | "precheck" | "annotation_quality";

/** 只展示随算子发布的公开样片，播放器不使用用户草稿或回执中的地址。 */
export interface VideoDemo {
  title: string;
  description: string;
  before: string;
  after?: string;
}

/** 请求与成功输出始终来自同一个示例。 */
export interface ExamplePair {
  example_input: unknown;
  example_output: unknown;
}

/** 按服务端声明的顺序切换示例，各自保留编辑草稿。 */
export interface TestExample extends ExamplePair {
  name: string;
  show_video?: boolean;
}

/** 对应服务端 TaskDefinition 公开字段，执行依赖不会进入详情。 */
export interface TaskDefinition extends OperatorSummary, ExamplePair {
  input_type:
    "object" | "array" | "string" | "number" | "integer" | "boolean" | "null";
  input_hint?: string;
  parameters?: OperatorParameter[];

  output_hint?: string;
  json_result_field?: string;
  result_view?: ResultView;

  test_examples?: TestExample[];
  setup_hint?: string;
  limits?: { label: string; description: string }[];
  video_demo?: VideoDemo;
  external_data?: string;
  external_action?: string;
}

/** 任务服务按当前工作台的连接补充示例和普通执行资格。 */
export interface OperatorDetailData extends TaskDefinition {
  example_model_field?: string;
  availability: "AVAILABLE" | "UNAVAILABLE";
}

/** 一次选择模板的输入、输出和演示资源，避免请求与返回示例错配。 */
export function operatorExample(item: OperatorDetailData, index: number) {
  if (!item.test_examples) {
    return item;
  }
  const example = item.test_examples[index];
  if (!example) {
    return { ...item, video_demo: undefined };
  }
  return {
    ...item,
    example_input: example.example_input,
    example_output: example.example_output,
    video_demo: example.show_video ? item.video_demo : undefined,
  };
}

/** API 文档和在线测试使用同一份完整请求。 */
export function operatorSubmitExample(item: OperatorDetailData) {
  return { operator_id: item.operator_id, data: item.example_input };
}

/** 生成控制台详情路径，与后端使用同一个算子 ID。 */
export function operatorPath(id: string) {
  return "/operators/" + encodeURIComponent(id);
}

/** 原片由算子声明，浏览器使用同源的静音预览和封面。 */
export function operatorComparison(item: OperatorDetailData) {
  const originals = item.video_demo;
  if (!originals) {
    return [];
  }
  const base = operatorPath(item.operator_id);
  const clips = [
    {
      side: "before",
      label: originals.after ? "处理前" : "输入视频",
      original: originals.before,
    },
  ];
  if (originals.after) {
    clips.push({ side: "after", label: "处理后", original: originals.after });
  }
  return clips.map(({ side, ...clip }) => ({
    ...clip,
    preview: base + "/" + side + ".mp4",
    poster: base + "/" + side + ".webp",
  }));
}

/** 通过当前登录态读取完整定义。 */
export function getOperator(id: string, signal: AbortSignal) {
  return request<OperatorDetailData>("/internal" + operatorPath(id), {
    signal,
  });
}

/** 分页读取单个目录，保留其各自的协议类型。 */
async function listDirectory<T>(path: string, signal: AbortSignal) {
  const items: T[] = [];
  let cursor: string | undefined;
  do {
    const params = new URLSearchParams({ limit: "100" });
    if (cursor) {
      params.set("cursor", cursor);
    }
    const page: { items: T[]; next_cursor?: string } = await request(
      path + "?" + params,
      { signal },
    );
    items.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return items;
}

/** 查看独立算子的已登记卡片。 */
export function listOperators(signal: AbortSignal) {
  return listDirectory<OperatorSummary>("/internal/operators", signal);
}
