/** 用显式录制空间和上传替身检查原文回填、错误重试及取消。 */
import {
  h,
  mount,
  screen,
  fireEvent,
  click,
  fill,
  element,
  until,
  failure,
} from "./console.mjs";
import test from "node:test";
import assert from "node:assert/strict";
import { OperatorDetail } from "../src/features/operators/operator-detail.tsx";
import {
  testMediaFields,
  replaceMediaAddress,
} from "../src/features/operators/test-media-fields.ts";

const path = "/operators/las_video_depth";
const post = "POST /internal/operators/test-media";
const detail = {
  operator_id: "las_video_depth",
  name: "视觉深度估计",
  category: "火山数据湖",
  input_type: "object",
  example_input: { video_url: "https://example.org/clip.mp4" },
  example_output: { artifacts: [] },
  external_data: "向 LAS 发送本次输入",
};
const locations = "GET /internal/datasets/locations";
const routes = {
  ["GET /internal" + path]: detail,
  [locations]: {
    items: [
      { connection_id: "one", bucket: "camera", prefix: "raw/" },
      { connection_id: "two", bucket: "lab", prefix: "source/" },
    ],
  },
};

/** 同值的另一条视频、时间戳和相机类型必须逐字保留。 */
test("按输入路径替换视频、MCAP 和 IMU，保留其他原文", () => {
  const draft =
    '{"video_url":["same","same"], "n":9007199254740993,"camera_type":"stereo"}';
  const fields = testMediaFields(draft);
  assert.deepEqual(
    fields.map((f) => f.path),
    ["video_url[0]", "video_url[1]"],
  );
  assert.equal(
    replaceMediaAddress(draft, fields[1], "new"),
    draft.replace(',"same"', ',"new"'),
  );
  const inputs = testMediaFields(
    JSON.stringify({
      inputs: [{ format: "mcap", video_uri: "" }, { imu_uri: "" }],
      assets: [{ uri: "asset" }],
      url: "clip",
      camera_type: "stereo",
    }),
  );
  assert.deepEqual(
    inputs.map((field) => field.path),
    ["url", "inputs[0].video_uri", "inputs[1].imu_uri", "assets[0].uri"],
  );
  assert.equal(inputs[1].accept, ".mcap");
  assert.equal(inputs[2].accept, ".csv");
  assert.deepEqual(testMediaFields("{"), []);
  assert.deepEqual(testMediaFields('{"inputs":{"batch":{}}}'), []);
});

/** 同一个文件可手动重试；上传成功不代替运行确认。 */
test("选择录制空间后上传，失败保留输入，成功回填对应地址", async (t) => {
  const { calls, handlers } = mount(
    t,
    h(OperatorDetail, { operatorID: detail.operator_id }),
    {
      ...routes,
      [post]: failure(502, "录制空间写入失败"),
    },
    path + "?view=test",
  );
  await screen.findByPlaceholderText("粘贴 HTTPS 文件地址");
  fill('[placeholder="粘贴 HTTPS 文件地址"]', "https://example.org/edited.mp4");
  const draft = element("textarea").value;
  assert.match(draft, /edited.mp4/);
  await click("上传文件 video_url");
  await screen.findByText("选择本地文件");
  fill("dialog select", "two");
  const picker = element('dialog input[type="file"]');
  fireEvent.change(picker, {
    target: { files: [new File(["fake"], "bad.exe")] },
  });
  await screen.findByText(/请选择以下格式/);
  const file = new File(["test"], "sample.MP4");
  fireEvent.change(picker, { target: { files: [file] } });
  await click("上传并填入");
  await screen.findByText("录制空间写入失败");
  assert.equal(element("textarea").value, draft);
  assert.equal(calls.at(-1).body, file);
  assert.equal(calls.at(-1).options.headers.get("X-Recording-ID"), "two");
  const url = "https://example.org/upload.mp4?e=1&token=test";
  handlers[post] = { url };
  await click("上传并填入");
  await screen.findByText(/sample.MP4 已上传/);
  assert.equal(JSON.parse(element("textarea").value).video_url, url);
  assert.equal(calls.filter((c) => c.key === post).length, 2);
  await click("运行测试");
  await screen.findByText("确认发送本次输入");
  await click("取消");
  await click("恢复示例");
  assert.deepEqual(JSON.parse(element("textarea").value), detail.example_input);
});

/** 停止请求后，迟到的成功结果不能影响 JSON。 */
test("取消上传忽略迟到的响应，缺少录制源时保留手填", async (t) => {
  let finish;
  const { calls, handlers } = mount(
    t,
    h(OperatorDetail, { operatorID: detail.operator_id }),
    {
      ...routes,
      [post]: () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    },
    path + "?view=test",
  );
  await click("上传文件 video_url");
  await screen.findByText("选择本地文件");
  fill("dialog select", "one");
  fireEvent.change(element('dialog input[type="file"]'), {
    target: { files: [new File(["clip"], "input.mp4")] },
  });
  await click("上传并填入");
  await click("取消上传");
  assert.equal(calls.at(-1).options.signal.aborted, true);
  finish({ url: "https://example.org/late.mp4" });
  await until(() => !document.querySelector("dialog"));
  handlers[locations] = { items: [] };
  await click("上传文件 video_url");
  await screen.findByText(/暂无可用的录制空间/);
  await click("取消");
  assert.deepEqual(JSON.parse(element("textarea").value), detail.example_input);
});
