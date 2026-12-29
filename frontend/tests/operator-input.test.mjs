/** 仅使用本地输入，验证确认前检查和编辑区示例，不触发模型或网络请求。 */
import {
  operatorExample,
  operatorSubmitExample,
} from "../src/adapters/operators/catalog.ts";
import test from "node:test";
import assert from "node:assert/strict";
import {
  initialTestDraft,
  validateTestJSON,
} from "../src/features/operators/operator-test-input.ts";

/** 原始输入保持不变，禁止把数值字符串、数组或空值按对象提交。 */
test("独立算子按 JSON 顶层类型校验，整数保留原始精度", () => {
  for (const [type, valid, invalid] of [
    ["string", '"文本"', "false"],
    ["array", "[]", "{}"],
    ["object", "{}", "null"],
    ["null", "null", "[]"],
    ["boolean", "false", '"false"'],
    ["number", "1e3", '"1"'],
    ["integer", "9007199254740993", "1.0"],
    ["integer", "0", "2e3"],
  ]) {
    const item = { input_type: type };
    assert.equal(validateTestJSON(valid, item), "");
    assert.match(validateTestJSON(invalid, item), /类型/);
  }
});

/** 无默认模型时必须显式填写名称。只编辑副本，不把示例占位值作为模型提交。 */
test("模型字段和输入体积在外发确认前检查", () => {
  const item = {
    input_type: "object",
    example_model_field: "model_name",
    example_input: { model_name: "placeholder" },
  };
  const draft = initialTestDraft(item);
  assert.equal(item.example_input.model_name, "placeholder");
  assert.match(validateTestJSON(draft, item), /模型 ID/);
  assert.equal(validateTestJSON('{"model_name":"fixture"}', item), "");
  assert.match(validateTestJSON("{", item), /有效的 JSON/);
  const large = JSON.stringify({ text: "汉".repeat(175000) });
  assert.match(validateTestJSON(large, item), /512 KiB/);
});

/** 只在打码测试中拦截示例目录，不改写用户输入的视频签名。 */
test("隐私打码使用处理前原片，发送前必须替换 TOS 占位目录", () => {
  const original = "https://example.test/card.MOV?e=123&token=fixture";
  const item = {
    parameters: [
      {
        name: "output_tos_path",
        type: "string",
        format: "tos_directory",
        required: true,
      },
    ],
    input_type: "object",
    example_input: {
      url: original,
      output_tos_path: "tos://your-bucket/privacy-results",
    },
  };
  const draft = initialTestDraft(item);
  assert.equal(JSON.parse(draft).url, original);
  assert.match(validateTestJSON(draft, item), /your-bucket/);
  for (const path of [
    undefined,
    "tos://bucket/",
    "https://cdn.example.test/out",
    "kodo://bucket/out",
    "tos://bucket/out?query",
    "tos://bucket/out#fragment",
    "tos://bucket/../out",
  ]) {
    const data = JSON.stringify({ url: original, output_tos_path: path });
    assert.match(validateTestJSON(data, item), /output_tos_path/);
  }
  assert.equal(
    validateTestJSON(draft.replace("your-bucket", "demo"), item),
    "",
  );
  assert.equal(validateTestJSON(draft, { ...item, parameters: [] }), "");
});

/** 同一种格式可用于其他字段，未声明格式的字段不触发特定服务的检查。 */
test("目录格式按声明的字段名检查", () => {
  const item = {
    input_type: "object",
    parameters: [{ name: "destination", format: "tos_directory" }],
  };
  assert.equal(validateTestJSON("{}", item), "");
  assert.match(
    validateTestJSON('{"destination":"invalid"}', item),
    /destination/,
  );
  assert.equal(
    validateTestJSON('{"destination":"tos://bucket/out"}', item),
    "",
  );
});

/** 模板内容与是否预览视频相互独立，恢复的旧草稿不能决定媒体来源。 */
test("样片和测试输入均由定义选择", () => {
  const item = {
    video_demo: { before: "https://example.test/demo.mp4" },
    test_examples: [
      {
        name: "视频",
        example_input: { url: "fixture" },
        example_output: { verdict: "PASS" },
        show_video: true,
      },
      {
        name: "统计",
        example_input: { assets: [] },
        example_output: { total: 2 },
      },
    ],
  };
  const first = operatorExample(item, 0);
  const second = operatorExample(item, 1);
  assert.equal(first.video_demo, item.video_demo);
  assert.equal(second.video_demo, undefined);
  assert.equal(operatorExample(item, -1).video_demo, undefined);
  assert.equal(
    operatorExample({ video_demo: item.video_demo }, 0).video_demo,
    item.video_demo,
  );
  assert.deepEqual(JSON.parse(initialTestDraft(second)), { assets: [] });
  assert.deepEqual(operatorSubmitExample(second).data, { assets: [] });
  assert.deepEqual(second.example_output, { total: 2 });
  assert.deepEqual(first.example_output, { verdict: "PASS" });
});
