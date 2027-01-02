/** 使用工作台会话和浏览器交互验证采集文档，不启动设备服务。 */
import {
  h,
  mount,
  member,
  screen,
  click,
  element,
  failure,
  until,
  fill,
  fireEvent,
} from "./console.mjs";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import * as Detail from "../src/features/datasets/dataset-detail.tsx";
import Page from "../src/app/capture-api/page.tsx";
import Datasets from "../src/app/datasets/page.tsx";
import { loginDestination } from "../src/features/accounts/console-routes.ts";

const path = "/capture-api";
const session = "GET /internal/auth/me";

/** 登录前禁止渲染业务内容，普通成员登录后回到文档。 */
test("未登录访问采集 API 时保留工作台深链", async (t) => {
  const { navigation } = mount(
    t,
    h(Page.default),
    { [session]: failure(401, "请登录") },
    path,
  );
  await until(() => navigation.length === 1);
  assert.equal(navigation[0], "/login?next=%2Fcapture-api");
  assert.equal(
    loginDestination(member.role, "https://console.test" + navigation[0]),
    path,
  );
  assert.equal(screen.queryByText("API 上传"), null);
});

/** 采集与数据集同为工作台一级入口，管理导航仍然隐藏。 */
test("成员侧栏提供数据采集，数据集页头不重复列出", async (t) => {
  mount(
    t,
    h(Datasets.default),
    { [session]: member, "GET /internal/datasets": { items: [] } },
    "/datasets",
  );
  const link = await screen.findByRole("link", { name: "数据采集" });
  assert.ok(link.closest("nav"));
  assert.equal(link.getAttribute("href"), path);
  assert.equal(screen.queryByRole("link", { name: "采集 API" }), null);
  assert.deepEqual(
    screen
      .getAllByRole("navigation")
      .map((nav) => nav.getAttribute("aria-label")),
    ["采集", "数据", "训练", "通用"],
  );
  assert.equal(screen.queryByRole("link", { name: "平台管理" }), null);
});

/** 已有共享引用时只能查看关联数据集，不能重复登记或删除原件。 */
test("从已登记的采集返回数据集详情", async (t) => {
  mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures": [
        {
          id: "rec_bound",
          name: "关节采集",
          managed: true,
          state: "SEALED",
          dataset_id: "ds_bound",
          parts: 1,
          bytes: 512,
        },
      ],
      "GET /internal/captures/ros2": {
        domain_id: 5,
        types: ["sensor_msgs/msg/JointState"],
      },
    },
    path,
  );
  await screen.findByText("已登记");
  screen.getByRole("heading", { name: "数据采集" });
  assert.equal(
    screen.getByRole("link", { name: "查看数据集" }).getAttribute("href"),
    "/datasets/ds_bound",
  );
  assert.equal(screen.queryByRole("button", { name: "登记数据集" }), null);
  assert.equal(screen.queryByRole("button", { name: "删除" }), null);
});

/** 对照实际复制的 JSON、命令和响应，验证内容字节、幂等头和只读边界。 */
test("普通成员可复制五种操作和 ROS 2 示例，全程没有设备请求", async (t) => {
  const { calls } = mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures/ros2": {
        domain_id: 5,
        types: ["sensor_msgs/msg/JointState"],
      },
      "GET /internal/captures": [],
    },
    path,
  );
  const writeText = t.mock.fn();
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  t.after(() => {
    Reflect.deleteProperty(navigator, "clipboard");
  });
  await click("API 上传");
  await screen.findByText("/v1/captures/{recording_id}");
  await click("接口参考");
  assert.equal(
    screen.getByRole("link", { name: "数据采集" }).getAttribute("aria-current"),
    "page",
  );
  for (const op of ["begin", "part", "finish", "status", "abort"]) {
    await click(new RegExp("^" + op));
    await click("请求示例");
    const json = element(".capture-panel pre code").textContent;
    const body = JSON.parse(json);
    assert.equal(body.op, op);
    assert.equal(body.capture_id, "trial-008");
    if (op === "part") {
      assert.equal(
        createHash("sha256").update(body.jsonl).digest("hex"),
        body.sha256,
      );
      assert.equal(Buffer.byteLength(body.jsonl), 65);
    }
    await click("cURL");
    await click("复制cURL");
    await screen.findByText("已复制");
    const curl = writeText.mock.calls.at(-1).arguments[0];
    assert.ok(curl.includes(json));
    assert.ok(curl.includes("$PILAS_BASE_URL/v1/captures/$PILAS_RECORDING_ID"));
    assert.equal(curl.includes("Idempotency-Key:"), op !== "status");
    await click("响应示例");
    assert.equal(
      JSON.parse(element(".capture-panel pre code").textContent).capture_id,
      body.capture_id,
    );
    assert.equal(screen.queryByText("已复制"), null);
  }
  await click("ROS 2");

  await click("复制话题查询命令");
  await screen.findByText("已复制");
  const command = writeText.mock.calls.at(-1).arguments[0];
  assert.match(document.body.textContent, /sensor_msgs\/msg\/JointState/);
  assert.match(command, /ROS_DOMAIN_ID=5\nros2 topic list -t/);
  assert.equal(screen.queryByRole("button", { name: /启动.*发射器/ }), null);
  assert.deepEqual(
    calls.map((call) => call.key),
    [
      session,
      "GET /internal/captures",
      "GET /internal/captures/ros2",
      "GET /internal/captures/ros2",
    ],
  );
});

/** 创建时只提交工作台 Key 编号，登记后打开共享详情。 */
test("成员新建授权并登记服务端已封存的录制", async (t) => {
  const item = {
    id: "rec_01",
    name: "夹持实验",
    state: "SEALED",
    parts: 12,
    bytes: 256,
  };
  const { calls, navigation } = mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures/ros2": {
        domain_id: 5,
        types: ["sensor_msgs/msg/JointState"],
      },
      "GET /internal/captures": [item],
      "GET /internal/tokens": [{ id: "client", name: "设备" }],
      "POST /internal/captures": { ...item, state: "WAITING" },
      "POST /internal/captures/rec_01/register": { dataset_id: "ds_01" },
    },
    path,
  );
  await click("API 上传");
  await click("新建上传录制");
  fill("dialog input", "夹持实验");
  await screen.findByRole("option", { name: /设备 · client/ });
  fireEvent.change(element("dialog select"), { target: { value: "client" } });
  await click("创建录制");
  await screen.findByText("录制已创建");
  const request = calls.find((call) => call.key === "POST /internal/captures");
  assert.deepEqual(request.body, { name: "夹持实验", api_key_id: "client" });
  assert.match(element("dialog pre").textContent, /rec_01/);
  await click("知道了");
  await click("登记数据集");
  await click("确认登记");
  await until(() => navigation.includes("/datasets/ds_01"));
});

/** 预览失败时仍可确认原始录制格式并下载原件。 */
test("设备登记详情仅展示封存后的 LeRobot", async (t) => {
  const { calls } = mount(
    t,
    h(Detail.DatasetDetail, { id: "ds_01" }),
    {
      "GET /internal/datasets/ds_01": {
        dataset_id: "ds_01",
        name: "机械臂",
        preview_kind: "episodes",
        format: "LEROBOT_V3",
        source: "CAPTURE",
      },
      "GET /internal/datasets/ds_01/preview": failure(503, "暂时无法预览录制"),
      "GET /internal/datasets/ds_01/download": failure(409, "录制暂不可下载"),
    },
    "/datasets/ds_01",
  );
  await screen.findByText("暂时无法预览录制");
  window.sessionStorage.setItem("pilas.login.jwt", "header.payload.signature");
  await click("下载 LeRobot");
  await screen.findByText("录制暂不可下载");
  assert.equal(
    calls
      .find((c) => c.key.endsWith("/download"))
      .options.headers.get("Authorization"),
    "Bearer header.payload.signature",
  );
  assert.ok(screen.getAllByText(/LeRobot/).length > 0);
});

/** 普通成员直接启动网关订阅，无需创建 API 凭证或自行运行接收器。 */
test("ROS 2 计划读取配置，允许调整话题并停止本人接收", async (t) => {
  const row = {
    id: "rec_ros",
    name: "模拟采集",
    managed: true,
    state: "RECEIVING",
    bytes: 600,
    parts: 1,
  };
  const { calls } = mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures": [row],
      "GET /internal/captures/ros2": {
        domain_id: 5,
        action_types: ["sensor_msgs/msg/JointState"],
        types: ["sensor_msgs/msg/JointState", "sensor_msgs/msg/Image"],
      },
      "POST /internal/captures/ros2": { ...row, state: "STARTING" },
      "POST /internal/captures/rec_ros/receiver": {},
    },
    path,
  );
  await click("启动 ROS 2 接收器");
  await until(() => element("dialog code").textContent === "ROS_DOMAIN_ID=5");
  fill('dialog input[name="name"]', "模拟采集");
  fill('dialog input[name="task"]', "放下方块");
  fill('dialog input[name="device"]', "模拟机械臂");
  await click("移除话题 2");
  await click("添加话题");
  await click("移除话题 2");
  fireEvent.click(screen.getByLabelText(/将话题 1 写为动作指令/));
  await click("启动接收");
  await until(() => !screen.queryByRole("dialog"));
  const start = calls.find(
    (call) => call.key === "POST /internal/captures/ros2",
  );
  assert.deepEqual(start.body, {
    task: "放下方块",
    name: "模拟采集",
    device: "模拟机械臂",
    seconds: 60,
    streams: [
      {
        key: "joints",
        topic: "/pilas_sim/joint_states",
        message_type: "sensor_msgs/msg/JointState",
        hz: 20,
        action: true,
      },
    ],
  });
  await click("停止接收并封存");
  await until(() => calls.some((call) => call.key.endsWith("/receiver")));
  assert.deepEqual(calls.find((call) => call.key.endsWith("/receiver")).body, {
    action: "stop",
  });
});

/** 下载和查看命令不发起录制，域编号来自网关。 */
test("用户在本机运行发射器，页面只提供脚本与命令", async (t) => {
  const { calls } = mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures/ros2": {
        domain_id: 5,
        action_types: ["sensor_msgs/msg/JointState"],
        types: ["sensor_msgs/msg/JointState", "sensor_msgs/msg/Image"],
      },
      "GET /internal/captures": [],
    },
    path,
  );
  const script = await screen.findByRole("link", { name: "下载本地发射器" });
  assert.equal(script.getAttribute("href"), "/samples/ros_publisher.py");
  assert.ok(script.hasAttribute("download"));
  await screen.findByText(
    "docker run --rm --init -i --network host -e ROS_DOMAIN_ID=5 -e FASTDDS_BUILTIN_TRANSPORTS=UDPv4 ros:jazzy-ros-core python3 -u - < ros_publisher.py",
  );
  assert.doesNotMatch(document.body.textContent, /make ros-publisher/);
  await screen.findByText("ROS_DOMAIN_ID=5 python3 ros_publisher.py");
  assert.equal(screen.queryByText("模拟 ROS 2 数据"), null);
  assert.ok(calls.every((call) => call.key.startsWith("GET ")));
});

/** 切换协议时只显示该协议的采集、状态筛选器和文档。 */
test("按接入方式分开我的采集和开发文档", async (t) => {
  const base = { parts: 1, bytes: 200, state: "SEALED" };
  mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures": [
        { ...base, id: "rx", name: "现场关节", managed: true },
        {
          ...base,
          id: "sub",
          name: "双路联调",
          managed: true,
          state: "RECEIVING",
          parts: 0,
          topics: [
            {
              topic: "/arm/joints",
              message_type: "sensor_msgs/msg/JointState",
              hz: 20,
            },
          ],
        },
        { ...base, id: "api", name: "外部力传感器", managed: false },
      ],
      "GET /internal/captures/ros2": {
        domain_id: 42,
        types: ["sensor_msgs/msg/JointState"],
      },
    },
    path,
  );
  await screen.findByText("现场关节");
  assert.equal(screen.queryByText("外部力传感器"), null);
  await click("进行中");
  screen.getByText("等待消息");
  screen.getByText("/arm/joints");
  assert.equal(screen.queryByText("现场关节"), null);
  screen.getByText("双路联调");
  await click("Python 发射器");
  assert.match(document.body.textContent, /create_publisher/);
  await click("话题与消息");
  await screen.findByText("sensor_msgs/msg/JointState");
  await click("故障排查");
  assert.match(document.body.textContent, /ROS_DOMAIN_ID=42/);
  await click("API 上传");
  screen.getByText("外部力传感器");
  assert.equal(screen.queryByText("双路联调"), null);
  screen.getByRole("heading", { name: "API 开发文档" });
  await click("重试与封存");
  screen.getByText("重试与断点续传");
});

/** 纯数值录制按 Parquet 帧窗口读取，拖动和逐帧切换不依赖设备通道。 */
test("设备 API 生成 LeRobot，详情展示状态、动作和统一帧时钟", async (t) => {
  const root = "GET /internal/datasets/ds";
  const reads = [];
  mount(
    t,
    h(Detail.DatasetDetail, { id: "ds" }),
    {
      [root]: {
        dataset_id: "ds",
        name: "测力",
        format: "LEROBOT_V3",
        source: "CAPTURE",
        preview_kind: "episodes",
        device: "夹爪 01",
        duration_ns: 30700000000,
      },
      [root + "/preview"]: {
        samples: [
          {
            sample_id: "one",
            input_revision: "abc",
            episode: {
              episode_index: 0,
              length: 4,
              fps: 2,
              cameras: [],
              trajectory_window: 2,
            },
          },
        ],
        page: 1,
        page_size: 20,
        total: 1,
      },
      [root + "/preview/trajectory"]: ({ query }) => {
        assert.equal(query.get("input_revision"), "abc");
        assert.equal(query.get("episode"), "0");
        const start = Number(query.get("start"));
        reads.push(start);
        return {
          start,
          timestamps: [start / 2, (start + 1) / 2],
          features: [
            {
              key: "observation.state",
              names: ["force.sensor", "force.pressure"],
              values: [
                [2 + start, 3 + start],
                [6, 7],
              ],
            },
            {
              key: "action",
              names: ["grip.target"],
              values: [[11 + start, 12 + start]],
            },
          ],
        };
      },
    },
    "/datasets/ds",
  );
  const frames = await screen.findByRole("button", {
    name: /帧数据/,
    expanded: false,
  });
  assert.deepEqual(reads, []);
  fireEvent.click(frames);
  await screen.findByText("force.sensor");
  screen.getByText("2");
  screen.getByText("4 帧");
  assert.equal(screen.queryByLabelText("搜索本页样本"), null);
  assert.equal(screen.queryByText("此 Episode 暂无动作标注。"), null);
  screen.getByText("夹爪 01");
  assert.equal(screen.queryByText("30.7 秒"), null);
  screen.getByRole("button", { name: "下载 LeRobot" });
  fireEvent.click(screen.getByRole("button", { name: "下一帧" }));
  await screen.findByText("3");
  fireEvent.click(screen.getByText("force.pressure"));
  screen.getByRole("img", { name: "force.pressure 变化曲线" });
  await click("action");
  screen.getByText("12");
  assert.deepEqual(reads, [0]);
  fireEvent.change(screen.getByLabelText("录制时间位置"), {
    target: { value: "1.5" },
  });
  await screen.findByText("14");
  screen.getByText("第 4 帧 / 共 4 帧");
  screen.getByText("1.500 s");
  assert.deepEqual(reads, [0, 2]);
  await click("播放");
  await screen.findByRole("button", { name: "播放" });
  fireEvent.click(screen.getByRole("button", { name: "上一帧" }));
  await screen.findByText("13");
  await click("存储与读取");
  screen.getByText("30.7 秒");
  screen.getByText("网关托管 · LeRobot");
});

/** 采集失败时显示网关提供的安全诊断和可查日志的录制编号。 */
test("断流与存储故障提供不同的排查路径", async (t) => {
  const detail = "第 2 路在录制第 1 至 2 秒缺少连续采样";
  const failed = { managed: true, state: "FAILED", parts: 2, bytes: 512 };
  mount(
    t,
    h(Page.default),
    {
      [session]: member,
      "GET /internal/captures": [
        {
          ...failed,
          id: "rec_gap",
          name: "动作录制",
          failure: "INVALID_SAMPLE",
          failure_detail: detail,
        },
        {
          ...failed,
          id: "rec_store",
          name: "相机录制",
          failure: "STORAGE_UNAVAILABLE",
        },
        { ...failed, id: "rec_unknown", name: "异常录制", failure: "REJECTED" },
      ],
      "GET /internal/captures/ros2": {
        domain_id: 5,
        types: ["sensor_msgs/msg/JointState"],
      },
    },
    path,
  );
  await screen.findByText(detail);
  screen.getByText("rec_gap");
  screen.getByText(/录制文件写入或回读失败/);
  screen.getByText(/核对网关日志/);
  assert.equal(screen.queryByRole("button", { name: "登记数据集" }), null);
});
