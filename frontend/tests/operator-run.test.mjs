/** 控制台在线测试与任务中心共用成员接口。网络由本地替身接管。 */
import test from "node:test";
import assert from "node:assert/strict";
import { submitOperatorTask } from "../src/adapters/operators/runs.ts";
import {
  getTaskDetail,
  taskReceiptHref,
} from "../src/adapters/task-center/tasks.ts";

/** 逐次外发确认随普通运行提交，回执深链只需要算子 ID 和任务号。 */
test("成员直接提交并从任务中心恢复算子回执", async (t) => {
  const id = "task_" + "a".repeat(32);
  const operator = "example_operator";
  const calls = [];
  t.mock.method(globalThis, "fetch", async (url, options) => {
    calls.push({ url, options });
    return Response.json({
      metadata: {
        task_id: id,
        task_status: calls.length === 1 ? "PENDING" : "COMPLETED",
      },
    });
  });

  const payload = JSON.stringify({ operator_id: operator, data: { index: 1 } });
  const receipt = await submitOperatorTask(payload, true, "member-submit");
  assert.equal(receipt.metadata.task_id, id);
  assert.equal(calls[0].url, "/internal/operators/submit");
  assert.equal(
    calls[0].options.headers.get("Idempotency-Key"),
    "member-submit",
  );
  assert.deepEqual(JSON.parse(calls[0].options.body), {
    operator_id: operator,
    data: { index: 1 },
    confirm_external: true,
  });

  const task = { id, resource_id: operator, kind: "console" };
  assert.equal(taskReceiptHref(task), "/operators/" + operator + "?task=" + id);
  const detail = await getTaskDetail(task, new AbortController().signal);
  assert.equal(detail.status, "COMPLETED");
  assert.equal(calls.length, 2);
  assert.equal(calls[1].url, "/internal/operators/poll");
  assert.deepEqual(JSON.parse(calls[1].options.body), {
    operator_id: operator,
    task_id: id,
  });
  for (const { options } of calls) {
    assert.equal(options.credentials, "same-origin");
    assert.equal(options.method, "POST");
  }
});
