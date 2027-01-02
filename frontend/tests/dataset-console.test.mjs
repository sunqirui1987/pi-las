/** 模拟七牛目录与媒体接口，检查录制登记、校对、播放及导出时的真实页面交互。 */
import {
  h,
  mount,
  screen,
  fireEvent,
  click,
  fill,
  element,
  until,
  waitFor,
  failure,
} from "./console.mjs";
import test from "node:test";
import assert from "node:assert/strict";
import List from "../src/app/datasets/page.tsx";
import { DatasetDetail } from "../src/features/datasets/dataset-detail.tsx";
import { parseRelativeDirectory } from "../src/features/datasets/recording-directory.ts";

const root = { connection_id: "recording", bucket: "lab", prefix: "raw/" };
const dataset = {
  dataset_id: "record",
  name: "清理桌面",
  location: { ...root, prefix: "raw/table/" },
  episodes: 2,
  source: "KODO",
  preview_kind: "episodes",
};
const path = "/internal/datasets";
const detail = path + "/record";
const directoryCheck = "POST " + path + "/directory-check";
const checked = { input_revision: "rev-7", cameras: 2, episodes: 2 };
const listRoutes = {
  ["GET " + path]: ({ query }) => ({ items: query.get("q") ? [] : [dataset] }),
  ["GET " + path + "/locations"]: { items: [root] },
  [directoryCheck]: checked,
};
const directoryInput = '[placeholder="例如：project1/"]';

/** 已打开弹窗时只操作该层的提交按钮。 */
function confirmDialog() {
  fireEvent.click(element('dialog button[type="submit"]'));
}

/** 目录按完整 UTF-8 字节长度和相对路径校验。 */
test("保留有效目录字符并拒绝无效路径", () => {
  for (const value of [
    "",
    "/clip",
    "a//b",
    "../clip",
    "a/./b",
    "a\\b",
    "https://video.test",
    "片".repeat(340),
  ]) {
    assert.equal(parseRelativeDirectory(root, value), undefined);
  }
  assert.equal(
    parseRelativeDirectory(root, "机械臂/批次 1").prefix,
    "raw/机械臂/批次 1/",
  );
});

/** 游标失败可以重试；同一份预检的登记重试复用幂等键。 */
test("浏览子目录、校验并重试登记", async (t) => {
  let offline = true;
  const post = "POST " + path;
  const { calls, navigation, handlers } = mount(
    t,
    h(List.default),
    {
      ...listRoutes,
      ["GET " + path + "/directories"]: ({ query }) => {
        if (query.get("prefix") !== "raw/") {
          return { prefixes: [] };
        }
        if (!query.get("marker")) {
          return { prefixes: ["raw/one/"], marker: "page2" };
        }
        return offline ? failure(500, "分页失败") : { prefixes: ["raw/two/"] };
      },
      [post]: () => failure(500, "登记未确认"),
    },
    "/datasets",
  );
  await click("新建数据集");
  await click("浏览目录");
  await click("加载更多目录");
  offline = false;
  await click("重试加载更多");
  await click("two");
  await click("使用此目录");
  await screen.findByText(/校验通过/);
  confirmDialog();
  await screen.findByText("登记未确认");
  handlers[post] = dataset;
  confirmDialog();
  await until(() => navigation[0] === "/datasets/record");
  const attempts = calls.filter((c) => c.key === post);
  assert.equal(attempts.length, 2);
  assert.deepEqual(attempts[0].body, {
    location: { ...root, prefix: "raw/two/" },
    input_revision: "rev-7",
    name: "two",
  });
  assert.equal(
    attempts[0].options.headers.get("Idempotency-Key"),
    attempts[1].options.headers.get("Idempotency-Key"),
  );
});

/** 设备采集跳转到独立页面，禁止仅填写名称就创建数据集。 */
test("新建数据集只提交已校验目录，设备采集直接打开采集 API", async (t) => {
  const { calls } = mount(t, h(List.default), listRoutes, "/datasets");
  await click("新建数据集");
  await screen.findByLabelText("录制目录");
  assert.equal(screen.queryByText("暂不绑定"), null);
  fill('[placeholder="例如：桌面抓取"]', "整理任务");
  assert.equal(element('dialog button[type="submit"]').disabled, true);
  fireEvent.submit(element("dialog form"));
  const link = screen.getByRole("link", { name: "设备采集" });
  assert.equal(link.getAttribute("href"), "/capture-api");
  assert.equal(link.closest("dialog"), element("dialog"));
  assert.equal(
    calls.some((call) => call.key.startsWith("POST ")),
    false,
  );
});

/** 绑定前旧修订作废，输入改动后不能把旧校验结果提交给另一个路径。 */
test("未绑定的数据集从详情页绑定录制", async (t) => {
  const bind = "POST " + detail + "/binding";
  const { calls, handlers } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...listRoutes,
      ["GET " + detail]: {
        ...dataset,
        location: undefined,
        source: "UNBOUND",
        preview_kind: undefined,
      },
      [directoryCheck]: () => failure(422, "目录未就绪"),
      [bind]: dataset,
    },
    "/datasets/record",
  );
  await click("绑定目录");
  await screen.findByPlaceholderText("例如：project1/");
  fill(directoryInput, "table");
  await click("校验目录");
  await screen.findByText("目录未就绪");
  handlers[directoryCheck] = checked;
  await click("重新校验");
  await screen.findByText(/校验通过/);
  fill(directoryInput, "other/");
  assert.equal(element("dialog button[type=submit]").disabled, true);
  await click("校验目录");
  await screen.findByText(/校验通过/);
  confirmDialog();
  await until(() => calls.some((c) => c.key === bind));
  assert.equal(
    calls.find((c) => c.key === bind).body.location.prefix,
    "raw/other/",
  );
});

/** 换绑提交带原位置，保存失败保留草稿，删除仅针对登记编号。 */
test("搜索、换绑及删除录制登记", async (t) => {
  const patch = "PATCH " + detail;
  const { calls, handlers } = mount(
    t,
    h(List.default),
    {
      ...listRoutes,
      [patch]: () => failure(409, "目录已变化"),
      ["DELETE " + detail]: dataset,
    },
    "/datasets",
  );
  await screen.findByText(dataset.name);
  fill('[placeholder="按中英文名称搜索"]', "不存在");
  await click("清空条件");
  await click("设置");
  await screen.findByDisplayValue("table/");
  handlers[directoryCheck] = { ...checked, format: "LEROBOT_V3" };
  fill(directoryInput, "new");
  await click("校验目录");
  await screen.findByText(/校验通过/);
  const format = screen.getByLabelText("数据格式");
  fireEvent.change(format, { target: { value: "MCAP" } });
  await screen.findByText(/目录实际为 LeRobot/);
  assert.equal(element("dialog button[type=submit]").disabled, true);
  fireEvent.change(format, { target: { value: "LEROBOT_V3" } });
  fireEvent.change(screen.getByLabelText("显示名称（可选）"), {
    target: { value: "搬运" },
  });
  await click("保存修改");
  await screen.findByText("目录已变化");
  handlers[patch] = dataset;
  await click("保存修改");
  await until(() => !document.querySelector("dialog"));
  const change = calls.find((c) => c.key === patch).body;
  assert.deepEqual(change.directory.previous_location, dataset.location);
  assert.equal(change.directory.location.prefix, "raw/new/");
  assert.equal(change.directory.expected_format, "LEROBOT_V3");
  await click("删除");
  await click("确认删除");
  await until(() => calls.some((c) => c.key === "DELETE " + detail));
});

const segments = [{ start: 1, end: 2, skill: "Pick", description: "夹取" }];
const sample = {
  sample_id: "sample",
  primary_action: "first",
  input_revision: "rev-7",
  episode: {
    episode_index: 0,
    length: 80,
    fps: 10,
    tasks: ["取瓶"],
    action_segments: segments,
    cameras: ["front", "left_wrist", "right_wrist", "head"].map(
      (camera_key) => ({ camera_key, from_seconds: 0, to_seconds: 8 }),
    ),
  },
  annotations: [
    {
      id: "first",
      node: "动作",
      field: "结果",
      kind: "actions",
      text: JSON.stringify({ task_description: "取瓶", segments }),
    },
  ],
};
const empty = {
  sample_id: "missing",
  episode: { episode_index: 1, length: 80, fps: 10, cameras: [] },
};
const video = "GET " + detail + "/preview/video";
const preview = "GET " + detail + "/preview";
const resultRoutes = {
  ["GET " + detail]: { ...dataset, is_result: true },
  [preview]: ({ query }) => ({
    result_revision: "current",
    page: Number(query.get("page")),
    page_size: 1,
    total: 2,
    samples: [query.get("page") === "2" ? empty : sample],
  }),
  [video]: ({ query }) => ({
    play_url:
      "https://media.test/" + query.get("camera_key") + ".mp4?token=fixture",
    expires_at: Math.floor(Date.now() / 1000) + 3600,
    from_seconds: 0,
    to_seconds: 8,
  }),
  ["GET " + detail + "/quality"]: {
    total: 2,
    annotated: 1,
    actions: 1,
    inspect: [1],
  },
  ["GET " + path + "/result-targets"]: {
    items: [{ ...root, connection_id: "output", prefix: "out/" }],
  },
};

/** 模拟当前地址的元数据。即使 React 稍后才绑定机位，也能通过 readyState 读到就绪状态。 */
function ready(video, duration) {
  const source = video.src;
  Object.defineProperty(video, "readyState", {
    configurable: true,
    /** 换源后新地址必须重新加载元数据，不能沿用上一条直链的就绪状态。 */
    get() {
      return video.src === source
        ? HTMLMediaElement.HAVE_METADATA
        : HTMLMediaElement.HAVE_NOTHING;
    },
  });
  Object.defineProperty(video, "duration", {
    configurable: true,
    value: duration,
  });
  video.play = async () => {};
  video.pause = () => {};
  video.currentTime = 0;
  fireEvent.loadedMetadata(video);
}

/** 验证多视角按最长轨道同步、变速、逐帧定位、解码失败与重载。 */
test("录制播放器对齐多个机位并处理视频失效", async (t) => {
  const { calls, handlers } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    resultRoutes,
    "/datasets/record",
  );
  await click("多视角");
  await until(() => document.querySelectorAll("video").length === 3);
  const [main, left, right] = document.querySelectorAll("video");
  ready(main, 8);
  ready(left, 7);
  ready(right, 6);
  await click("播放");
  main.currentTime = 4;
  fireEvent.timeUpdate(main);
  assert.equal(left.currentTime, 4);
  fill('[aria-label="播放速度"]', "2");
  assert.equal(right.playbackRate, 2);
  await click("下一帧");
  assert.equal(main.currentTime, 4.1);
  await click("上一帧");
  fill("input[type=range]", "8");
  await click("播放");
  assert.equal(main.currentTime, 0);
  main.currentTime = 8;
  fireEvent.ended(main);
  assert.equal(right.currentTime, 6);
  await click("左腕相机");
  assert.equal(document.querySelectorAll("video").length, 1);
  handlers[video] = () => failure(409, "修订已变化");
  fireEvent.error(element("video"));
  await click("重新加载视频");
  await screen.findByText("修订已变化");
  handlers[video] = resultRoutes[video];
  await click("刷新录制列表");
  await until(() => calls.filter((c) => c.key === preview).length === 2);
  assert.equal(
    calls.find((c) => c.key === video).query.get("input_revision"),
    "rev-7",
  );
});

/** HTTP 工作台按签发原址加载视频，不能强制升级协议或经网关转发。 */
test("HTTP 页面直连 HTTP 录制域名", async (t) => {
  const address = "http://media.test/front.mp4?token=fixture";
  const { calls } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [video]: () => ({
        play_url: address,
        expires_at: Math.floor(Date.now() / 1000) + 3600,
        from_seconds: 0,
        to_seconds: 8,
      }),
    },
    "/datasets/record",
  );
  await until(() => document.querySelector("video"));
  assert.equal(window.location.protocol, "http:");
  const player = element("video");
  assert.equal(player.src, address + "#t=0,8");
  ready(player, 8);
  await click("下一帧");
  assert.equal(player.currentTime, 0.1);
  assert.equal(calls.filter((call) => call.key === video).length, 1);
});

/** 分片内偏移只影响实际视频，时间轴、切换机位和续签沿用相对时间。 */
test("共享 MP4 按机位偏移定位、片尾重播和休眠后续签", async (t) => {
  const cameras = [
    { camera_key: "front", from_seconds: 12, to_seconds: 20 },
    { camera_key: "left_wrist", from_seconds: 25, to_seconds: 33 },
  ];
  const item = { ...sample, episode: { ...sample.episode, cameras } };
  let signed = 0;
  const { calls } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: { page: 1, page_size: 1, total: 1, samples: [item] },
      [video]: ({ query }) => {
        const camera = cameras.find(
          (entry) => entry.camera_key === query.get("camera_key"),
        );
        signed++;
        return {
          ...camera,
          play_url: "https://media.test/recording.mp4?token=" + signed,
          expires_at: Math.floor(Date.now() / 1000) + (signed === 1 ? 1 : 3600),
        };
      },
    },
    "/datasets/record",
  );
  await until(() => document.querySelector("video"));
  const front = element("video");
  assert.match(front.src, /token=1#t=12,20$/);
  ready(front, 100);
  await waitFor(() => assert.equal(front.currentTime, 12));
  await click("多视角");
  await until(() => document.querySelectorAll("video").length === 2);
  const wrist = document.querySelectorAll("video")[1];
  ready(wrist, 150);
  await waitFor(() => assert.equal(wrist.currentTime, 25));
  await click("播放");
  front.currentTime = 15;
  fireEvent.timeUpdate(front);
  assert.equal(wrist.currentTime, 28);
  fireEvent.error(front);
  await until(() => front.src.includes("token=3"));
  ready(front, 100);
  await waitFor(() => assert.equal(front.currentTime, 15));
  assert.equal(calls.filter((call) => call.key === video).length, 3);
  front.currentTime = 20;
  fireEvent.timeUpdate(front);
  assert.equal(front.currentTime, 19.9);
  assert.equal(wrist.currentTime, 32.9);
  await click("播放");
  assert.equal(front.currentTime, 12);
  assert.equal(wrist.currentTime, 25);
  await click("下一帧");
  assert.equal(front.currentTime, 12.1);
  assert.equal(wrist.currentTime, 25.1);
});

/** 模拟长时间停留，续签不打断当前播放，过期后直接使用预取的地址。 */
test("工作台播放自动续签且保留位置", async (t) => {
  const originalTimer = window.setTimeout.bind(window);
  let renew;
  t.mock.method(window, "setTimeout", (callback, delay, ...args) => {
    if (delay >= 30000) {
      renew = callback;
      return 0;
    }
    return originalTimer(callback, delay, ...args);
  });
  let issued = 0;
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [video]: () => {
        issued++;
        return {
          play_url: "https://media.test/front.mp4?token=" + issued,
          expires_at: Math.floor(Date.now() / 1000) + (issued === 1 ? 2 : 3600),
          from_seconds: 0,
          to_seconds: 8,
        };
      },
    },
    "/datasets/record",
  );
  await until(() => document.querySelector("video"));
  const front = element("video");
  ready(front, 8);
  fill("input[type=range]", "3");
  const first = renew;
  first();
  await until(() => renew !== first);
  assert.match(front.src, /token=1#/);
  fireEvent.error(front);
  await until(() => front.src.includes("token=2"));
  ready(front, 8);
  await waitFor(() => assert.equal(front.currentTime, 3));
  assert.equal(issued, 2);
});

/** 托管机位沿用摘要核验后的同源文件，切换时释放内存地址。 */
test("托管 MP4 仍可播放", async (t) => {
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [video]: () =>
        new Response("模拟视频", { headers: { "Content-Type": "video/mp4" } }),
    },
    "/datasets/record",
  );
  await until(() => document.querySelector("video"));
  const managed = element("video");
  assert.match(managed.src, /^blob:/);
  ready(managed, 8);
  await click("下一帧");
  assert.equal(managed.currentTime, 0.1);
});

/** 导出只传结果连接，标注变更更新当前清单并在重试时固定幂等键。 */
test("定位待复核示范、导出和弹窗校对", async (t) => {
  const review = "POST " + detail + "/reviews";
  const deliver = "PUT " + detail + "/export";
  const { calls, handlers, navigation } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [review]: () => failure(500, "保存未确认"),
      [deliver]: {
        files: 8,
        reused: 2,
        bytes: 4096,
        bucket: "lab",
        prefix: "out/record/",
      },
    },
    "/datasets/record",
  );
  await screen.findByText("附加标注 1 / 2");
  assert.equal(document.querySelector(".dataset-browser pre"), null);
  await click("存储与读取");
  await screen.findByText("数据集 ID");
  await click("导出 LeRobot 文件");
  await screen.findByRole("option", { name: /lab/ });
  assert.equal(
    calls.some((c) => c.key === deliver),
    false,
  );
  await click("确认导出");
  await screen.findByText(/已核验 8 个文件/);
  assert.deepEqual(calls.find((c) => c.key === deliver).body, {
    connection_id: "output",
  });
  await click("关闭弹窗");
  fill('[placeholder="本页编号 / 任务"]', "空白");
  await click("清空搜索");
  fill('[aria-label="定位待复核示范"]', "1");
  await screen.findByText("该 Episode 没有相机视频");
  await click("上一页");
  await click("Episode 0 步骤");
  await screen.findByText("动作时序");
  assert.equal(document.querySelector(".annotation-step pre"), null);
  assert.equal(screen.queryByRole("button", { name: "校对" }), null);
  await click("关闭弹窗");
  await click(/Pick · 夹取/);
  assert.equal(element("input[type=range]").value, "1");
  assert.equal(screen.queryByLabelText("子任务指令"), null);
  await click("编辑时间轴");
  assert.ok(screen.getByRole("dialog", { name: "编辑动作时间轴 · Episode 0" }));
  await click("删除片段");
  await click("撤销");
  fireEvent.change(screen.getByLabelText("结束（秒）"), {
    target: { value: "0" },
  });
  assert.ok(screen.getByRole("button", { name: "保存到云端" }).disabled);
  await click("取消");
  await click("编辑时间轴");
  assert.equal(screen.getByLabelText("结束（秒）").value, "2");
  fireEvent.change(screen.getByLabelText("子任务指令"), {
    target: { value: "拿起绿瓶" },
  });
  fireEvent.change(screen.getByLabelText("结束（秒）"), {
    target: { value: "3" },
  });
  assert.match(
    element(".subtask-track").textContent,
    /覆盖 87\.5% · 70\/80 帧/,
  );
  await click("前 10 帧仅用总任务");
  await click("从首帧生效");
  assert.equal(screen.getByLabelText("开始（秒）").value, "1");
  assert.match(element(".subtask-track").textContent, /覆盖 100% · 80\/80 帧/);
  assert.match(element(".subtask-current").textContent, /提前生效/);
  await click("撤销");
  assert.match(element(".subtask-track").textContent, /前 10 帧仅用总任务/);
  await click("从首帧生效");
  await click("延续 50 帧");
  assert.match(element(".subtask-current").textContent, /动作结束后延续/);
  fireEvent.change(screen.getByLabelText("动作说明"), {
    target: { value: "夹起绿瓶" },
  });
  assert.equal(calls.filter((call) => call.key === review).length, 0);
  const alert = new window.Event("beforeunload", { cancelable: true });
  window.dispatchEvent(alert);
  assert.equal(alert.defaultPrevented, true);
  await click("保存到云端");
  await screen.findByText("保存未确认");
  assert.equal(screen.getByLabelText("子任务指令").value, "拿起绿瓶");
  assert.equal(navigation.length, 0);
  handlers[review] = { dataset_id: "record" };
  await click("保存到云端");
  await screen.findByText("已保存到七牛云");
  assert.equal(navigation.length, 0);
  assert.equal(document.querySelector("dialog"), null);
  const writes = calls.filter((c) => c.key === review);
  assert.equal(
    writes[0].options.headers.get("Idempotency-Key"),
    writes[1].options.headers.get("Idempotency-Key"),
  );
  assert.equal(writes[1].body.result_revision, "current");
  assert.equal(writes[1].body.name, undefined);
  const segment = JSON.parse(writes[1].body.changes[0].text).segments[0];
  assert.equal(segment.end, 3);
  assert.equal(segment.subtask, "拿起绿瓶");
  assert.equal(segment.start, 1);
  assert.equal(segment.subtask_start, 0);
});

/** 分组仅筛选本次名称搜索结果，待绑定项可直接从列表选目录。 */
test("按数据集来源筛选与直接绑定", async (t) => {
  mount(
    t,
    h(List.default),
    {
      ...listRoutes,
      ["GET " + path]: {
        items: [
          dataset,
          {
            ...dataset,
            dataset_id: "output",
            is_result: true,
            name: "处理结果",
          },
          {
            dataset_id: "empty",
            name: "等候录制",
            source: "UNBOUND",
            preview_kind: undefined,
          },
        ],
      },
    },
    "/datasets",
  );
  await click(/工作流结果 1/);
  assert.ok(screen.getByText("处理结果"));
  assert.equal(screen.queryByText(dataset.name), null);
  await click(/待绑定 1/);
  await click("绑定目录");
  await screen.findByPlaceholderText("例如：project1/");
  await click("关闭弹窗");
  await click(/全部 3/);
  assert.ok(screen.getByText(dataset.name));
});

/** 物品结果只读，点击时间定位到记录中的交互开始帧。 */
test("单机位物品步骤在弹窗查看与定位", async (t) => {
  const annotation = {
    id: "objects",
    node: "物品节点",
    field: "objects",
    text: JSON.stringify({
      objects: [
        {
          category: "工具",
          instances: [
            {
              id: "obj_001",
              name: "机械夹",
              description: "金属材质",
              interactions: [
                { start: 2, end: 4, arm: "right_arm", evidence: "握住夹子" },
              ],
            },
          ],
        },
      ],
    }),
  };
  const item = {
    ...sample,
    episode: { ...sample.episode, cameras: sample.episode.cameras.slice(0, 1) },
    annotations: [annotation],
  };
  const review = "POST " + detail + "/reviews";
  const { calls, navigation } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [review]: { dataset_id: "record" },
      [preview]: {
        result_revision: "current",
        page: 1,
        page_size: 10,
        total: 1,
        samples: [item],
      },
    },
    "/datasets/record",
  );
  await screen.findByText("前置相机");
  assert.equal(document.querySelector(".dataset-camera-picker"), null);
  await click("Episode 0 步骤");
  await screen.findByText("物品识别");
  await screen.findByText("右臂");
  assert.equal(document.querySelector("dialog pre"), null);
  assert.equal(document.querySelector("dialog input,dialog textarea"), null);
  assert.equal(screen.queryByRole("button", { name: "校对" }), null);
  await click(/0:02.00 – 0:04.00/);
  assert.equal(document.querySelector("dialog"), null);
  assert.equal(element("input[type=range]").value, "2");
  await click("Episode 0 步骤");
  await screen.findByText("机械夹");
  assert.equal(navigation.length, 0);
  assert.equal(calls.filter((call) => call.key === review).length, 0);
});

/** 候选 SOP 不引入动作字段，点击时间后返回同一条录制。 */
test("候选 SOP 以步骤和时间展示", async (t) => {
  const entry = {
    id: "sop",
    node: "步骤定位",
    kind: "sop",
    field: "segments",
    text: JSON.stringify({
      segments: [{ start: 1, end: 2, description: "移动瓶子" }],
    }),
  };
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: {
        page: 1,
        page_size: 10,
        total: 1,
        samples: [
          {
            ...sample,
            primary_action: undefined,
            episode: { ...sample.episode, action_segments: [] },
            annotations: [entry],
          },
        ],
      },
    },
    "/datasets/record",
  );
  await click("Episode 0 步骤");
  await screen.findByText("候选 SOP");
  await screen.findByText("移动瓶子");
  assert.equal(document.querySelector("dialog textarea,dialog input"), null);
  assert.equal(screen.queryByText("复制到时间轴编辑"), null);
  await click(/0:01.00 – 0:02.00/);
  assert.equal(element("input[type=range]").value, "1");
});

/** 格式选择仅用来约束识别结果，切换到匹配格式才允许原样登记。 */
test("登记多格式目录拒绝误标", async (t) => {
  const { calls } = mount(
    t,
    h(List.default),
    {
      ...listRoutes,
      [directoryCheck]: {
        format: "MCAP",
        detail: "1 个通道 · 2 条消息",
        files: 1,
        input_revision: "rev-1",
        episodes: 0,
        cameras: 0,
      },
      ["POST " + path]: { dataset_id: "native" },
    },
    "/datasets",
  );
  await click("新建数据集");
  await screen.findByPlaceholderText("例如：project1/");
  const selector = screen.getByLabelText("数据格式");
  fireEvent.change(selector, { target: { value: "HDF5" } });
  fill(directoryInput, "recording/");
  await click("校验目录");
  await screen.findByText(/目录实际为 MCAP/);
  assert.equal(element('dialog button[type="submit"]').disabled, true);
  fireEvent.change(selector, { target: { value: "MCAP" } });
  await screen.findByText("1 个通道 · 2 条消息");
  confirmDialog();
  await until(() => calls.some((c) => c.key === "POST " + path));
  assert.equal(
    calls.find((c) => c.key === "POST " + path).body.expected_format,
    "MCAP",
  );
});

/** 回车只预检当前路径，手填名称保留，编辑路径后旧修订立即失效。 */
test("手填目录回车校验不会触发创建", async (t) => {
  const { calls } = mount(t, h(List.default), listRoutes, "/datasets");
  await click("新建数据集");
  const input = await screen.findByLabelText("录制目录");
  assert.equal(screen.queryByRole("button", { name: "校验目录" }), null);
  fill('[placeholder="例如：桌面抓取"]', "手填名称");
  fill(directoryInput, "table");
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByText(/校验通过/);
  assert.equal(screen.getByLabelText("数据集名称").value, "手填名称");
  assert.equal(element('dialog button[type="submit"]').disabled, false);
  fill(directoryInput, "other/");
  assert.equal(screen.queryByText(/校验通过/), null);
  assert.equal(element('dialog button[type="submit"]').disabled, true);
  assert.equal(
    calls.some((call) => call.key === "POST " + path),
    false,
  );
});

/** 失败时展示容器摘要和原因，重试仅提交固定修订，已成功后切换到标准播放器。 */
test("原始录制失败后可重试转换并切换到 LeRobot", async (t) => {
  let retried = false;
  const retryPath = "POST " + detail + "/conversion/retry";
  const { calls } = mount(t, h(DatasetDetail, { id: "record" }), {
    ["GET " + detail]: () => ({
      ...dataset,
      format: retried ? "LEROBOT_V3" : "MCAP",
      preview_kind: retried ? "episodes" : "containers",
      conversion: {
        state: retried ? "READY" : "FAILED",
        revision: "original",
        attempts: 1,
        input_format: "MCAP",
        failure: retried ? "" : "读取原件失败",
      },
    }),
    ["GET " + detail + "/preview"]: () =>
      retried
        ? {
            format: "LEROBOT_V3",
            empty: true,
            samples: [],
            page: 1,
            page_size: 20,
            total: 0,
          }
        : {
            format: "MCAP",
            samples: [],
            page: 1,
            page_size: 20,
            total: 1,
            containers: [
              { name: "demo.mcap", size: 5024, detail: "MCAP 录制" },
            ],
            topics: [
              {
                name: "/camera",
                type: "sensor_msgs/msg/Image",
                encoding: "cdr",
                samples: 17,
              },
            ],
          },
    [retryPath]: () => {
      retried = true;
      return { dataset_id: "record" };
    },
  });
  await screen.findByText("读取原件失败");
  await screen.findByText("demo.mcap");
  screen.getByRole("table", { name: "ROS 2 话题清单" });
  await click("重试转换");
  await until(() => !screen.queryByText("读取原件失败"));
  assert.deepEqual(calls.find((c) => c.key === retryPath).body, {
    revision: "original",
  });
  await screen.findByText("LeRobot");
});

/** 批量导入验证父目录、保留重试键，并按回执选定分区恢复。 */
test("批量导入启动、失败恢复和进度刷新", async (t) => {
  const batches = "/internal/dataset-batches";
  const post = "POST " + batches;
  const page = {
    batch_id: "batch-1",
    name: "训练集",
    scanned: true,
    total: 1,
    completed: 0,
    failed: 1,
    bytes: 42,
    episodes: 2,
    items: [
      {
        position: 1,
        phase: "EXPORT",
        dataset_id: "record",
        failure: "CONFLICT",
      },
    ],
  };
  const { calls, handlers } = mount(
    t,
    h(List.default),
    {
      ...listRoutes,
      "GET /internal/workflows": { items: [] },
      ["GET " + path + "/result-targets"]: { items: [] },
      ["GET " + batches]: [],
      [post]: failure(500, "作业受理未确认"),
      ["GET " + batches + "/batch-1"]: page,
      ["POST " + batches + "/batch-1/retry"]: {},
    },
    "/datasets",
  );
  await click("新建数据集");
  await click("批量导入");
  await screen.findByRole("option", { name: /lab/ });
  fireEvent.change(screen.getByLabelText("批次名称"), {
    target: { value: "训练集" },
  });
  fireEvent.change(screen.getByLabelText("录制源"), {
    target: { value: "recording" },
  });
  const input = screen.getByLabelText(/父目录（相对录制源）/);
  fireEvent.change(input, { target: { value: "../越界" } });
  assert.equal(screen.getByRole("button", { name: "开始导入" }).disabled, true);
  fireEvent.change(input, { target: { value: "day1" } });
  await click("开始导入");
  await screen.findByText("作业受理未确认");
  handlers[post] = page;
  await click("开始导入");
  await screen.findByText(/导出 CONFLICT/);
  const attempts = calls.filter((item) => item.key === post);
  assert.deepEqual(attempts[0].body, {
    name: "训练集",
    root: { ...root, prefix: "raw/day1/" },
  });
  assert.equal(
    attempts[0].options.headers.get("Idempotency-Key"),
    attempts[1].options.headers.get("Idempotency-Key"),
  );
  handlers["GET " + batches + "/batch-1"] = {
    ...page,
    completed: 1,
    failed: 0,
    items: [{ position: 1, phase: "DONE" }],
  };
  await click("重试录制 1");
  await screen.findByText(/完成 1 \/ 1/);
  assert.deepEqual(calls.find((c) => c.key.endsWith("/retry")).body, {
    position: 1,
  });
});

/** 扫描中断时暂停轮询，用户可以从零号检查点恢复。 */
test("分区扫描错误与录制失败分开显示", async (t) => {
  const batches = "/internal/dataset-batches";
  const page = {
    batch_id: "scan",
    name: "设备数据",
    scanned: false,
    scan_failure: "STORAGE_UNAVAILABLE",
    total: 0,
    completed: 0,
    failed: 0,
    bytes: 0,
    episodes: 0,
    items: [],
  };
  const detail = "GET " + batches + "/scan";
  const timers = t.mock.method(window, "setTimeout");
  const { calls, handlers } = mount(
    t,
    h(List.default),
    {
      ...listRoutes,
      "GET /internal/workflows": { items: [] },
      ["GET " + path + "/result-targets"]: { items: [] },
      ["GET " + batches]: [page],
      [detail]: page,
      ["POST " + batches + "/scan/retry"]: {},
    },
    "/datasets",
  );
  await click("新建数据集");
  await click("批量导入");
  await screen.findByRole("option", { name: /设备数据/ });
  fireEvent.change(screen.getByLabelText("导入记录"), {
    target: { value: "scan" },
  });
  await screen.findByText(/目录扫描失败/);
  assert.ok(screen.getByText(/完成 0 \/ 0 · 失败 0/));
  assert.equal(
    timers.mock.calls.some(({ arguments: args }) => args[1] === 3000),
    false,
  );
  handlers[detail] = { ...page, scanned: true, scan_failure: undefined };
  await click("重试扫描");
  await screen.findByText(/没有找到子目录/);
  assert.deepEqual(calls.find((c) => c.key.endsWith("/retry")).body, {
    position: 0,
  });
});

/** 无工作流时直接在原始示范建轨，保存时核对录制修订。 */
test("原始录制可在原链接保存人工子任务", async (t) => {
  const review = "POST " + detail + "/reviews";
  const { calls, navigation } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ["GET " + detail]: dataset,
      [preview]: {
        result_revision: "",
        page: 1,
        page_size: 10,
        total: 1,
        samples: [
          {
            ...sample,
            primary_action: undefined,
            annotations: [],
            episode: {
              ...sample.episode,
              tasks: [],
              action_segments: [],
              cameras: [],
            },
          },
        ],
      },
      [review]: { dataset_id: "record" },
    },
    "/datasets/record",
  );
  assert.equal(screen.queryByText("标注子任务"), null);
  await click("编辑时间轴");
  await click("从当前帧新建");
  fireEvent.change(screen.getByLabelText("子任务指令"), {
    target: { value: "夹住瓶子" },
  });
  await click("保存到云端");
  await screen.findByText("已保存到七牛云");
  assert.equal(navigation.length, 0);
  assert.equal(document.querySelector("dialog"), null);
  const [change] = calls.find((c) => c.key === review).body.changes;
  assert.equal(change.input_revision, "rev-7");
  assert.equal(change.id, "manual/actions");
  const saved = JSON.parse(change.text);
  assert.equal(saved.task_description, "");
  assert.equal(saved.segments[0].skill, "");
  assert.equal(saved.segments[0].subtask, "夹住瓶子");
});

/** 预检沿用原始动作，编辑时不能把接触描述冒充训练指令。 */
test("预检结果弹窗标明数据集和原始时间轴，保留空指令", async (t) => {
  const recording = {
    ...sample,
    primary_action: undefined,
    annotations: [],
    episode: {
      ...sample.episode,
      cameras: [],
      fps: 30,
      length: 240,
      action_segments: [
        {
          start: 115 / 30,
          end: 142 / 30,
          skill: "接触",
          description: "原作者逐帧标注 · 接触",
        },
      ],
    },
  };
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      ["GET " + detail]: {
        ...dataset,
        is_result: true,
        display_name: "画面异常预检 · 运行结果",
      },
      [preview]: { page: 1, page_size: 20, total: 1, samples: [recording] },
    },
    "/datasets/record?episode=0&at=4",
  );
  await click("编辑时间轴");
  const dialog = screen.getByRole("dialog", {
    description: "画面异常预检 · 运行结果",
  });
  assert.match(dialog.textContent, /沿用了原始录制的时间轴/);
  assert.match(dialog.textContent, /当前没有子任务指令/);
  assert.equal(screen.getByLabelText("子任务指令").value, "");
});

/** 刷新只用链接定位，子任务正文必须来自新版本返回的主轨。 */
test("校对版刷新后恢复第二页示范和子任务", async (t) => {
  const updated = [{ ...segments[0], subtask: "拿起绿瓶", subtask_start: 0 }];
  const { calls } = mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: ({ query }) => {
        assert.equal(query.get("page"), "2");
        return {
          page: 2,
          page_size: 20,
          total: 22,
          samples: [
            empty,
            {
              ...sample,
              episode: {
                ...sample.episode,
                episode_index: 21,
                cameras: [],
                action_segments: updated,
              },
              annotations: [
                {
                  ...sample.annotations[0],
                  text: JSON.stringify({
                    task_description: "取瓶",
                    segments: updated,
                  }),
                },
              ],
            },
          ],
        };
      },
    },
    "/datasets/record?episode=21&at=1",
  );
  await screen.findByText(/子任务指令 · 拿起绿瓶/);
  assert.equal(element("input[type=range]").value, "1");
  await click("第 1–80 帧 · 拿起绿瓶");
  assert.equal(element("input[type=range]").value, "0");
  await click("编辑时间轴");
  assert.equal(screen.getByLabelText("开始（秒）").value, "1");
  const dialog = screen.getByRole("dialog", { description: dataset.name });
  assert.match(dialog.textContent, /主轨来源 · 动作/);
  assert.doesNotMatch(dialog.textContent, /当前没有子任务指令/);
  assert.equal(screen.getByLabelText("子任务指令").value, "拿起绿瓶");
  assert.equal(calls.filter((call) => call.key.startsWith("POST")).length, 0);
});

test("点击其他 Episode 的步骤按钮只查看该行结果，关闭后留在该条示范", async (t) => {
  const second = {
    ...empty,
    annotations: [
      { id: "note", node: "拾取结果", field: "note", text: "第二条的检查结论" },
    ],
  };
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: {
        page: 1,
        page_size: 20,
        total: 2,
        samples: [sample, second],
      },
    },
    "/datasets/record",
  );
  await click("Episode 1 步骤");
  const dialog = screen.getByRole("dialog", { name: "Episode 1 · 步骤" });
  assert.match(dialog.textContent, /第二条的检查结论/);
  assert.doesNotMatch(dialog.textContent, /动作时序/);
  await click("关闭弹窗");
  assert.match(
    element(".episode-select[aria-current=true]").textContent,
    /Episode 1/,
  );
  await click("Episode 0 步骤");
  assert.match(
    screen.getByRole("dialog", { name: "Episode 0 · 步骤" }).textContent,
    /动作时序/,
  );
});

test("从样本行打开只读步骤，深度画面与原片共享相对时钟和播放控制", async (t) => {
  const annotations = [
    [
      "las_video_depth",
      {
        artifacts: [
          "part_00000.npz",
          "part_00001.npz",
          "depth_visualization.mp4",
          "depth_manifest.json",
        ],
      },
    ],
    [
      "las_embodied_precheck",
      {
        preset_checks: [
          {
            type: "video_basic_v2",
            summary: { total_count: 1, passed_count: 1 },
            items: [{ name: "blackScreen", status: "passed" }],
          },
        ],
      },
    ],
    [
      "embodied_annotation_quality_check",
      { verdict: "REJECT", metrics: { total_segments: 4, pass_rate: 0.75 } },
    ],
  ].map(([field, data]) => ({
    id: field,
    field,
    node: "示例节点",
    text: JSON.stringify(data),
  }));
  [annotations[0], annotations[1]] = [annotations[1], annotations[0]];
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      ["GET " + detail + "/preview/depth"]: ({ query }) => {
        assert.equal(query.get("annotation"), "las_video_depth");
        return new Response("depth", {
          headers: { "Content-Type": "video/mp4" },
        });
      },
      ["GET " + detail + "/preview/video"]: () =>
        new Response("original", { headers: { "Content-Type": "video/mp4" } }),
      [preview]: {
        page: 1,
        page_size: 20,
        total: 1,
        samples: [
          {
            ...sample,
            primary_action: undefined,
            episode: {
              ...sample.episode,
              cameras: [
                { camera_key: "front", from_seconds: 10, to_seconds: 18 },
              ],
            },
            annotations,
          },
        ],
      },
    },
    "/datasets/record",
  );
  await screen.findByRole("button", { name: "Episode 0 步骤" });
  assert.equal(document.querySelector(".dataset-steps"), null);
  fireEvent.click(element(".dataset-episodes li > .episode-steps"));
  const panel = screen.getByRole("dialog", { name: "Episode 0 · 步骤" });
  const steps = panel.querySelectorAll("details.annotation-step");
  assert.equal(steps.length, 3);
  assert.match(steps[0].textContent, /01画面预检.*1 \/ 1 项通过/);
  assert.match(steps[1].textContent, /02深度图播放器中显示/);
  assert.equal(steps[0].open, true);
  fireEvent.click(steps[0].querySelector("summary"));
  assert.equal(steps[0].open, false);
  await click("关闭弹窗");
  await until(() => document.querySelectorAll("video").length === 2);
  const [original, video] = document.querySelectorAll(
    ".dataset-media[data-split=true] video",
  );
  assert.equal(video.controls, false);
  ready(video, 8);
  ready(original, 24);
  await click("下一帧");
  assert.equal(video.currentTime, 0.1);
  assert.equal(original.currentTime, 10.1);
  fill('[aria-label="播放速度"]', "1.5");
  assert.equal(original.playbackRate, 1.5);
  assert.equal(video.playbackRate, 1.5);
  fill("input[type=range]", "3");
  assert.equal(original.currentTime, 13);
  assert.equal(video.currentTime, 3);
  assert.match(video.getAttribute("src"), /^blob:/);
  assert.doesNotMatch(
    panel.textContent,
    /移除标注|校对|恢复原值|预览草稿|更多|保存到云端|part_00000|\.mp4/,
  );
  assert.equal(panel.querySelector("input,textarea"), null);
  fireEvent.error(video);
  await screen.findByText(/深度画面暂时无法加载/);
  await click("重新加载视频");
  const retried = await screen.findByLabelText("深度图视频");
  ready(retried, 8);
  assert.equal(retried.currentTime, 3);
  await click("深度图");
  assert.equal(document.querySelectorAll("video").length, 1);
  assert.equal(original.currentTime, 13);
  assert.equal(document.querySelector("dialog"), null);
  assert.match(panel.textContent, /基础画质.*黑屏通过/);
  assert.match(panel.textContent, /质检结论 · 不通过.*通过率75%/);
  assert.equal(panel.querySelector("pre"), null);
});

test("按原文展示每帧的总任务，主轨描述与动作名称直接读取算子结果", async (t) => {
  const task = "Slide the tray to station C";
  const description = "夹爪将托盘推向 C 工位";
  const actions = [
    {
      start: 0,
      end: 0.5,
      skill: "Slide_C",
      description: "托盘向右滑动",
      subtask: "向右推托盘",
    },
  ];
  const item = {
    ...sample,
    episode: {
      ...sample.episode,
      tasks: [task],
      action_segments: actions,
      cameras: [],
      trajectory_window: 2,
      length: 2,
      fps: 2,
    },
    annotations: [
      {
        ...sample.annotations[0],
        operator_id: "embodied_action_timeline",
        text: JSON.stringify({
          task_description: description,
          segments: actions,
        }),
      },
    ],
  };
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: { page: 1, page_size: 20, total: 1, samples: [item] },
      [preview + "/trajectory"]: {
        start: 0,
        timestamps: [0, 0.5],
        features: [],
        task_indices: [0, 1],
        tasks: { 0: task, 1: "Inspect station C" },
      },
    },
    "/datasets/record",
  );
  await screen.findByText("第 1 帧 / 共 2 帧");
  assert.equal(element(".dataset-sample-task").textContent, task);
  assert.equal(element(".dataset-episode-heading p").textContent, task);
  fill('[placeholder="本页编号 / 任务"]', "station C");
  assert.equal(element(".dataset-sample-task").textContent, task);
  await click(/帧数据/);
  await screen.findByText("总任务");
  assert.equal(screen.getByText("总任务").nextElementSibling.textContent, task);
  assert.equal(
    screen.getByText("算子任务描述").nextElementSibling.textContent,
    description,
  );
  assert.match(element(".frame-index").textContent, /task_index0/);
  await click("Episode 0 步骤");
  const answer = element("dialog .annotation-answer");
  assert.ok(answer.textContent.includes(description));
  assert.ok(answer.textContent.includes("Slide_C"));
  await click("关闭弹窗");
  await click("下一帧");
  await screen.findByText("Inspect station C");
  assert.match(element(".frame-index").textContent, /task_index1/);
});

test("按原始帧读取任务、接触、事件与评分，观察结束后指令持续生效", async (t) => {
  const track = [
    {
      start: 0.1,
      end: 0.5,
      subtask: "靠近盒盖",
      skill: "移动",
      description: "移动夹爪",
    },
  ];
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: {
        page: 1,
        page_size: 20,
        total: 1,
        samples: [
          {
            ...sample,
            episode: {
              ...sample.episode,
              cameras: [],
              action_segments: track,
              trajectory_window: 4,
              length: 4,
              fps: 2,
            },
            annotations: [
              {
                ...sample.annotations[0],
                text: JSON.stringify({
                  task_description: "开盖",
                  segments: track,
                }),
              },
            ],
          },
        ],
      },
      [preview + "/trajectory"]: {
        start: 0,
        first_index: 100,
        timestamps: [0, 0.5, 1, 1.5],
        task_indices: [1, 1, 0, 0],
        tasks: { 0: "打开耳机盒", 1: "找到耳机盒" },
        frame_annotations: {
          "annotation.contact": { 2: 0 },
          "annotation.grasp_hand": { 2: 1 },
        },
        robot_type: "so_follower",
        feature_specs: {
          "observation.images.front": { dtype: "video", shape: [480, 854, 3] },
        },
        language_events: { 2: [{ role: "user", content: "现在开盖" }] },
        scores: { 2: { demo: { quality: 0.875 } } },
        features: [],
      },
    },
    "/datasets/record?episode=0&at=1",
  );
  await screen.findByRole("button", { name: /帧数据/, expanded: false });
  assert.equal(document.querySelector(".frame-details"), null);
  await click(/帧数据/);
  await screen.findByText("现在开盖");
  const fields = screen.getByRole("region", { name: "帧数据" });
  assert.match(
    fields.textContent,
    /总任务打开耳机盒生效子任务靠近盒盖annotation.contact0annotation.grasp_hand1评分 · demo \/ quality0.875/,
  );
  assert.match(fields.textContent, /原录制 index102/);
  assert.match(
    fields.textContent,
    /robot_typeso_follower.*observation.images.frontvideo \[480, 854, 3\]/,
  );
  assert.equal(element(".dataset-action-segment-label").textContent, "移动");
  assert.equal(
    element(".subtask-strip [aria-current=true]").textContent,
    "靠近盒盖",
  );
  await click("下一帧");
  assert.doesNotMatch(fields.textContent, /帧事件|评分|annotation.contact/);
  assert.match(fields.textContent, /生效子任务靠近盒盖/);
});

test("关节按轴名对齐状态与动作，共用范围和帧游标，异单位与扩展字段独立显示", async (t) => {
  const episode = {
    ...sample.episode,
    cameras: [],
    length: 3,
    fps: 2,
    trajectory_window: 3,
  };
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: {
        page: 1,
        page_size: 20,
        total: 1,
        samples: [{ ...sample, episode }],
      },
      [preview + "/trajectory"]: {
        start: 0,
        timestamps: [0, 0.5, 1],
        features: [
          {
            key: "observation.state",
            names: ["pan", "lift", "wrist"],
            units: ["deg", "deg", "deg"],
            values: [
              [0, 5.23456, 10],
              [2, 2, 2],
              [4, 5, 6],
            ],
          },
          {
            key: "action",
            names: ["lift", "pan", "wrist"],
            units: ["deg", "deg", "rad"],
            values: [
              [2, 2, 2],
              [10, 15, 20],
              [0, 0, 0],
            ],
          },
          {
            key: "observation.cdr.force",
            names: ["size"],
            values: [[3, 1, 2]],
          },
        ],
      },
    },
    "/datasets/record",
  );
  await screen.findByText("pan");
  const rows = document.querySelectorAll(".trajectory-row");
  assert.equal(rows.length, 5);
  const pan = rows[0];
  assert.equal(pan.querySelector("small").textContent.trim(), "0.0 – 20.0 deg");
  const [state, action] = pan.querySelectorAll("polyline");
  assert.equal(state.getAttribute("stroke-dasharray"), null);
  assert.ok(action.getAttribute("stroke-dasharray"));
  assert.match(state.getAttribute("points"), /600.00,50.00$/);
  assert.match(action.getAttribute("points"), /^0.00,50.00/);
  assert.doesNotMatch(rows[1].innerHTML, /NaN|Infinity/);
  assert.equal(rows[2].querySelectorAll("polyline").length, 1);
  screen.getByText("observation.cdr.force · size");
  await click("下一帧");
  assert.equal(pan.querySelector(".trajectory-values").textContent, "5.215.0");
  assert.match(pan.querySelector(".trajectory-values span").title, /5\.23456/);
  for (const cursor of document.querySelectorAll(".trajectory-plot span")) {
    assert.equal(cursor.style.left, "50%");
  }
  assert.equal(element(".episode-duration").textContent, "1.5 秒 · 3 帧");
  assert.equal(document.querySelector(".episode-thumbnail canvas"), null);
});

test("单帧示范中重名轴保持独立，超过 16 行可以翻组", async (t) => {
  const episode = {
    ...sample.episode,
    cameras: [],
    length: 1,
    trajectory_window: 1,
  };
  const names = [
    "joint",
    "joint",
    ...Array.from({ length: 14 }, (_, i) => "sensor." + i),
  ];
  mount(
    t,
    h(DatasetDetail, { id: "record" }),
    {
      ...resultRoutes,
      [preview]: {
        page: 1,
        page_size: 20,
        total: 1,
        samples: [{ ...sample, episode }],
      },
      [preview + "/trajectory"]: {
        start: 0,
        timestamps: [0],
        features: [
          { key: "observation.state", names, values: names.map((_, i) => [i]) },
          { key: "action", names: ["joint"], values: [[42]] },
        ],
      },
    },
    "/datasets/record",
  );
  await screen.findByText("1–16 / 17");
  assert.equal(document.querySelectorAll(".trajectory-row").length, 16);
  assert.equal(element(".trajectory-plot span").style.left, "50%");
  assert.equal(
    element(".trajectory-plot polyline").getAttribute("points"),
    "0.00,50.00 600.00,50.00",
  );
  await click("下一组");
  screen.getByText("42.0");
  assert.equal(element(".trajectory-plot polyline").dataset.feature, "action");
  await click("上一组");
  screen.getByText("sensor.13");
});
