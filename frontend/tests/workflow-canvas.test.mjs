/** 使用模拟回执验证画布进度与布局，不访问控制台或模型。 */
import { workflowFailure } from "../src/adapters/workflows/failure.ts";
import test from "node:test";
import assert from "node:assert/strict";
import {
  activeEpisode,
  isHistoricalRun,
  stepResultStatus,
  summarizeRun,
} from "../src/features/workflows/run-status.ts";
import {
  arrangeGraph,
  outputPosition,
  previewLayout,
} from "../src/features/workflows/canvas-layout.ts";

/** 同名算子在不同节点和不同 Episode 中独立计数。 */
function step(id, episode, status, reused = false) {
  return { node_id: id, episode, status, reused, operator_id: "fixture" };
}

/** 固定两张卡片和不连续的 Episode 编号，避免把数组位置当成编号。 */
function run(steps, status = "RUNNING", mode = "all") {
  return {
    status,
    mode,
    steps,
    revision: 2,
    input_dataset_id: "source",
    layout: { episodes: [0, 7], nodes: [{ id: "a" }, { id: "b" }] },
  };
}

test("首份回执和排队中的节点不会被误报为直连或完成", () => {
  const first = summarizeRun({ status: "PENDING", mode: "all" });
  assert.equal(first.publishing, false);
  assert.equal(first.cards.has("a"), false);
  const queued = summarizeRun(run([step("a", 0, "PENDING")], "PENDING"));
  assert.equal(queued.cards.get("a").label, "排队中");
  assert.equal(queued.cards.get("output").label, "等待发布");
});

test("第一个 Episode 仍在运行时状态和进度分别显示", () => {
  const steps = [
    step("a", 0, "RUNNING"),
    step("a", 7, "PENDING"),
    step("b", 0, "PENDING"),
  ];
  const progress = summarizeRun(run(steps));
  assert.equal(progress.focus, steps[0]);
  assert.equal(progress.cards.get("a").label, "运行中");
  assert.equal(progress.cards.get("a").completed, 0);
  assert.equal(progress.cards.get("a").total, 2);
  assert.equal(progress.cards.get("a").episode, 0);
  assert.equal(progress.cards.get("b").label, "等待上游");
});

test("只统计全部步骤完成的 Episode，允许固定查看已完成的条目", () => {
  const steps = [
    step("a", 0, "COMPLETED", true),
    step("a", 0, "COMPLETED", true),
    step("a", 7, "COMPLETED"),
    step("a", 7, "RUNNING"),
  ];
  const result = summarizeRun(run(steps));
  assert.equal(result.done, 3);
  assert.equal(result.total, 4);
  assert.equal(result.cards.get("a").completed, 1);
  assert.equal(result.cards.get("a").reused, 1);
  assert.equal(activeEpisode(steps), 7);
  assert.equal(activeEpisode(steps, 0), 0);
});

test("失败节点保留具体条目，下游停止等待", () => {
  const steps = [
    step("a", 0, "COMPLETED"),
    step("a", 7, "FAILED"),
    step("b", 0, "PENDING"),
  ];
  const failed = run(steps, "FAILED");
  const { focus, cards } = summarizeRun(failed);
  assert.equal(focus.episode, 7);
  assert.equal(cards.get("a").phase, "failed");
  assert.equal(cards.get("b").label, "未执行");
  assert.equal(stepResultStatus(steps[2], failed), "未执行");
  assert.equal(cards.get("output").label, "未发布");
});

test("局部运行区分缓存复用、未包含节点和输出状态", () => {
  for (const mode of ["node", "through"]) {
    const { cards } = summarizeRun(
      run([step("a", 7, "COMPLETED", true)], "COMPLETED", mode),
    );
    assert.equal(cards.get("a").label, "已复用");
    assert.equal(cards.get("b").label, "本次未包含");
    assert.equal(cards.get("output").label, "本次不发布");
  }
});

test("直连和完整执行只有拿到结果编号才能显示已发布", () => {
  const direct = run([]);
  direct.layout.nodes = [];
  assert.equal(summarizeRun(direct).publishing, true);
  const finished = run([step("a", 7, "COMPLETED")], "COMPLETED");
  assert.equal(summarizeRun(finished).cards.get("output").label, "未发布");
  finished.result_dataset_id = "result";
  assert.equal(summarizeRun(finished).cards.get("output").label, "已发布");
  finished.result_dataset_deleted = true;
  assert.equal(summarizeRun(finished).cards.get("output").label, "结果已删除");
});

test("变更输入、配置或正在提交时不把历史结果显示成新进度", () => {
  const old = run([], "COMPLETED");
  assert.equal(isHistoricalRun(old, "source", 2, false, false), false);
  assert.equal(isHistoricalRun(old, "other", 2, false, false), true);
  assert.equal(isHistoricalRun(old, "source", 3, false, false), true);
  assert.equal(isHistoricalRun(old, "source", 2, true, false), true);
  assert.equal(isHistoricalRun(old, "source", 2, false, true), true);
});

test("整理按连线方向排序，孤立节点互不重叠并保留原始布局以便撤销", () => {
  const nodes = ["b", "x", "a", "y"].map((id) => ({
    id,
    x: 0,
    y: 0,
    parameters: { k: id },
  }));
  const edges = [
    { from: "input", to: "a" },
    { from: "a", to: "b" },
    { from: "b", to: "output" },
  ];
  const arranged = arrangeGraph({ nodes, edges });
  const [b, x, a, y] = arranged.nodes;
  assert.ok(a.x < b.x && b.x < outputPosition(arranged).x);
  assert.ok(x.y > a.y && y.y > a.y && x.x !== y.x);
  assert.equal(a.parameters.k, "a");
  assert.equal(arranged.edges, edges);
  assert.equal(nodes[2].x, 0);
  assert.deepEqual(arrangeGraph(arranged), arranged);
});

/** 未知结果不承诺模型失败，不将某一次连接重置解释为所有故障的原因。 */
test("工作流失败提示保留诊断编号和未重发语义", () => {
  const code = "MODEL_RESULT_UNKNOWN";
  assert.match(workflowFailure(code), /未能确认模型结果/);
  assert.match(
    workflowFailure(code, true),
    /没有自动重发.*MODEL_RESULT_UNKNOWN/,
  );
  const step = {
    code: "OPERATOR_FAILED",
    message: "模型服务达到调用限制（HTTP 429）。",
  };
  assert.equal(workflowFailure(step.code, false, step), step.message);
  assert.match(workflowFailure(step.code, true, step), /429.*OPERATOR_FAILED/);
  assert.doesNotMatch(workflowFailure("TIMEOUT", false, step), /429/);
  assert.match(workflowFailure("OPERATOR_FAILED"), /模型 ID/);
  assert.match(workflowFailure("STORAGE_UNAVAILABLE"), /录制来源/);
  assert.equal(workflowFailure("OTHER_CODE", true), "OTHER_CODE");
});

/** 空图只显示两个固定端点，直连时才画线。 */
test("缩略图保留空图和直连的差异", () => {
  const empty = previewLayout({ nodes: null, edges: null });
  assert.deepEqual(
    empty.cards.map((node) => node.id),
    ["input", "output"],
  );
  assert.deepEqual(empty.edges, []);
  const edges = [{ from: "input", to: "output" }];
  const direct = previewLayout({ nodes: [], edges });
  assert.deepEqual(direct.cards, empty.cards);
  assert.deepEqual(direct.edges, edges);
});

/** 负坐标和偏离主链的实例都必须在预览框内，浏览目录不修改保存位置。 */
test("缩略图保留实际位置、断开的节点和输出端点顺序", () => {
  const nodes = [
    { id: "a", x: 1200, y: -900 },
    { id: "b", x: -700, y: 100 },
  ];
  const layout = previewLayout({ nodes, edges: [{ from: "input", to: "a" }] });
  const [input, a, b, output] = layout.cards;
  assert.ok(b.x < input.x && input.x < a.x && a.x < output.x);
  assert.ok(a.y < input.y && b.y > input.y);
  for (const node of layout.cards) {
    assert.ok(node.x >= 0 && node.x + layout.width <= 240);
    assert.ok(node.y >= 0 && node.y + layout.height <= 148);
  }
  assert.equal(nodes[0].y, -900);
  assert.equal(layout.edges.length, 1);
});

/** 同源两条分支占据不同的行，预览卡不挤占执行节点的位置。 */
test("分支和预览整理后保持连线与层级", () => {
  const graph = {
    nodes: ["left", "right", "after"].map((id) => ({ id, x: 0, y: 0 })),
    edges: [
      { from: "input", to: "left" },
      { from: "input", to: "right" },
      { from: "left", to: "after" },
      { from: "after", to: "output" },
      { from: "right", to: "output" },
      { from: "output", to: "preview" },
    ],
    preview: { x: 0, y: 0 },
  };
  const layout = arrangeGraph(graph);
  const [left, right, after] = layout.nodes;
  assert.equal(left.x, right.x);
  assert.notEqual(left.y, right.y);
  assert.ok(after.x > left.x);
  assert.ok(layout.preview.x > outputPosition(layout).x);
  assert.deepEqual(layout.edges, graph.edges);
  assert.ok(previewLayout(layout).cards.some((card) => card.id === "preview"));
});

test("两路输入快速插入追加卡，调整顺序不改变其他边，局部运行只提交所需登记", async () => {
  const {
    nodeLabel,
    ancestors,
    runInputs,
    connectionError,
    occupiedInput,
    insertData,
    moveEarlier,
    clearDisconnectedPrimary,
  } = await import("../src/features/workflows/flow-data.ts");
  const position = { x: 0, y: 0 };
  const graph = insertData(
    {
      nodes: [
        { id: "work", name: "识别", ref: { node_id: "op" }, ...position },
      ],
      edges: [
        { from: "input", to: "work" },
        { from: "work", to: "output" },
      ],
    },
    "input",
    "extra",
    position,
  );
  const link = { from: "extra", to: "work" };
  assert.equal(connectionError(graph, link), occupiedInput);
  const combined = insertData(graph, "append", "batch", position, link);
  assert.equal(nodeLabel(combined, "extra"), "输入数据集 2");
  assert.equal(nodeLabel(combined, "batch"), "追加数据集");
  assert.equal(nodeLabel(combined, "work"), "识别");
  assert.equal(nodeLabel(combined, "absent"), "未连接");
  assert.equal(nodeLabel(combined, "input"), "输入数据集");
  assert.equal(nodeLabel(combined, "output"), "输出数据集");
  assert.equal(connectionError(combined, { from: "extra", to: "preview" }), "");
  assert.match(
    connectionError(combined, { from: "work", to: "preview" }),
    /预览/,
  );
  assert.match(
    connectionError(combined, { from: "work", to: "batch" }),
    /循环/,
  );
  assert.match(
    connectionError(combined, { from: "input", to: "batch" }),
    /已有/,
  );
  assert.match(
    connectionError(combined, { from: "input", to: "extra" }),
    /端口/,
  );
  assert.deepEqual(
    ancestors(combined, "work"),
    new Set(["input", "extra", "batch"]),
  );
  const reordered = moveEarlier(combined, "batch", 1);
  assert.deepEqual(
    reordered.edges.map((edge) => edge.from),
    ["extra", "work", "input", "batch"],
  );
  assert.equal(moveEarlier(combined, "batch", 0), combined);
  const selected = { input: "A", extra: "B", unused: "X" };
  assert.deepEqual(runInputs(combined, selected), {
    dataset_id: "A",
    inputs: { extra: "B" },
  });
  assert.deepEqual(runInputs(graph, selected, "work"), {
    dataset_id: "A",
    inputs: undefined,
  });
  const single = { ...graph, edges: [link] };
  assert.deepEqual(runInputs(single, selected, "work"), {
    dataset_id: "",
    inputs: { extra: "B" },
  });
  const cleaned = clearDisconnectedPrimary({
    ...single,
    primary: "work",
    nodes: [{ id: "join", kind: "join", primary: "extra" }],
  });
  assert.equal(cleaned.primary, undefined);
  assert.equal(cleaned.nodes[0].primary, undefined);
  const layout = arrangeGraph(combined);
  assert.equal(layout.nodes.find((n) => n.id === "extra").x, 0);
  assert.ok(layout.nodes.find((n) => n.id === "extra").y > 0);
  assert.ok(
    layout.nodes.find((n) => n.id === "work").x >
      layout.nodes.find((n) => n.id === "batch").x,
  );
});

test("多来源回执按卡片显示实际录制数，局部运行不把主输入误报为已读取", () => {
  const result = run([], "COMPLETED");
  result.inputs = { b: "B" };
  result.layout.nodes = [
    { id: "b", kind: "input" },
    { id: "both", kind: "append" },
  ];
  result.layout.counts = { input: 2, b: 3, both: 5 };
  const { cards } = summarizeRun(result);
  assert.equal(cards.get("input").detail, "2 条 Episode");
  assert.equal(cards.get("b").detail, "3 条 Episode");
  assert.equal(cards.get("both").detail, "5 条 Episode");
  result.input_dataset_id = "";
  result.layout.counts = { b: 3 };
  const local = summarizeRun(result);
  assert.equal(local.cards.get("input").phase, "skipped");
  assert.equal(local.cards.get("both").phase, "skipped");
});
