"""逐个预检和运行本次导入的内置画布，不重复提交失败或状态未知的任务。"""

import json
from functools import partial

import requests

from gateway import Failure, code, poll, require

# 前八条各使用一个短片，九至十一条追加完整录制。采集登记复用第九条的追加能力。
EPISODES = (1, 1, 1, 1, 1, 1, 1, 1, 16, 16, 32)
STEPS = (3, 2, 2, 1, 2, 1, 1, 2, 0, 0, 0)


def prepare(api, binding, count, steps):
    """核对示范数和画布步骤，固定受理摘要。"""
    request = dict(binding)
    path = "/internal/workflows/" + request.pop("workflow_id")
    view = api.call(path + "/preflight", request)
    if not view["runnable"]:
        issues = ", ".join(code(i["code"]) for i in view["issues"])
        raise Failure("工作流预检被阻止 " + issues)
    require(view["episodes"] == count, "预检示范数量不一致")
    require(
        view["expanded_steps"] == steps and view["reused_steps"] == 0,
        "预检展开的算子步骤与画布不一致，或存在复用步骤",
    )
    require(view.get("basis"), "预检缺少受理摘要")
    return path, dict(request, basis=view["basis"]), view


def verify_annotations(run_id, steps, sample):
    """按运行、节点和输出字段逐项比较，两个同类节点也必须分别写回。"""
    published = {}
    for annotation in sample.get("annotations", []):
        key = annotation["id"]
        if key.startswith(run_id + "/"):
            require(key not in published, "同一工作节点的标注重复写入")
            published[key] = annotation
    require(len(published) == len(steps), "本次运行的算子标注数量不符")
    for step in steps:
        output = step["output"]
        key = f"{run_id}/{step['node_id']}/{output['field']}"
        annotation = published.pop(key, None)
        require(
            annotation is not None
            and step["episode"] == sample["episode"]["episode_index"]
            and annotation["operator_id"] == step["operator_id"]
            and annotation["field"] == output["field"]
            and annotation["text"] == output["text"]
            and isinstance(json.loads(output["text"]), dict),
            "结果标注与该条示范的算子输出不一致",
        )


def collect(api, prepared, run_id, report):
    """确认无步骤复用、所有步骤完成，实际打开云端结果核对示范数。"""
    path, request, view = prepared
    receipt = poll(
        lambda: api.call(path + "/runs/" + run_id),
        "status",
        {"PENDING", "RUNNING"},
        "COMPLETED",
        3600,
    )
    steps = receipt.get("steps", [])
    require(
        receipt["run_id"] == run_id
        and receipt["revision"] == request["revision"]
        and receipt["input_dataset_id"] == request["dataset_id"]
        and receipt.get("inputs", {}) == request.get("inputs", {}),
        "工作流输入或版本不符",
    )
    require(
        len(steps) == view["expanded_steps"]
        and all(s["status"] == "COMPLETED" and not s.get("reused") for s in steps),
        "存在跳过或未完成的算子步骤",
    )
    result = receipt.get("result_dataset_id")
    require(
        result and not receipt.get("result_dataset_deleted"), "运行缺少可读的结果数据集"
    )
    item = api.call("/internal/datasets/" + result)
    require(
        item.get("is_result")
        and item.get("result_directory")
        and item["episodes"] == view["episodes"],
        "结果登记或示范数异常",
    )
    if steps:
        sample = api.call(f"/internal/datasets/{result}/preview")["samples"][0]
        verify_annotations(run_id, steps, sample)
    action_steps = [
        step for step in steps if step.get("operator_id") == "embodied_action_timeline"
    ]
    if action_steps:
        require(len(action_steps) == 1, "样例动作节点应输出一条完整轨道")
        step = action_steps[0]
        output = step["output"]
        expected = json.loads(output["text"])["segments"]
        track = sample["episode"].get("action_segments", [])
        require(
            sample["episode"]["episode_index"] == step["episode"]
            and sample.get("primary_action")
            == f"{run_id}/{step['node_id']}/{output['field']}"
            and expected
            and len(track) == len(expected)
            and all(
                a.get("subtask")
                and a["subtask"] == b["subtask"].strip()
                and a["start"] == b["start"]
                and a.get("subtask_start") == b.get("subtask_start")
                and a["end"] == b["end"]
                for a, b in zip(track, expected, strict=True)
            ),
            "结果详情主轨与动作时序标注不一致或缺少子任务",
        )
        report(
            "结果详情子任务核验通过", run=run_id, dataset=result, segments=len(track)
        )
    report(
        "工作流完成",
        run=run_id,
        dataset=result,
        episodes=item["episodes"],
        steps=len(steps),
    )
    return result


def submit(api, prepared, report):
    """每条画布只提交一次，立即记录编号，等待阶段只按原编号查询。"""
    path, request, _ = prepared
    receipt = api.call(path + "/runs", request)
    run_id = receipt["run_id"]
    report("工作流受理", run=run_id)
    return run_id


def verify_all(api, bindings, report):
    """只运行 11 条已登记画布，采集合并由 testdata 单独结算。"""
    pending = {}
    failed = []
    results = {}
    plans = {}
    jobs = dict(enumerate(bindings, 1))

    def record(number, stage, **fields):
        """每行状态包含输入清单里的画布编号，便于定位并行任务。"""
        report(stage, number=number, workflow=jobs[number]["workflow_id"], **fields)

    def attempt(number, stage, task, *args):
        """隔离单条任务的预检、受理与结算故障。遇到中断信号仍由外层停止。"""
        try:
            return task(*args)
        except (
            Failure,
            requests.RequestException,
            KeyError,
            ValueError,
            StopIteration,
            IndexError,
            TypeError,
        ) as exc:
            failed.append(number)
            reason = str(exc) if isinstance(exc, Failure) else type(exc).__name__
            record(number, stage, error=reason)
            return None

    for number, binding in jobs.items():
        record(number, "工作流预检")
        count, steps = EPISODES[number - 1], STEPS[number - 1]
        plan = attempt(number, "工作流预检失败", prepare, api, binding, count, steps)
        if plan:
            plans[number] = plan
    require(plans, "没有通过预检的工作流")
    report("工作流预检汇总", passed=len(plans), total=len(jobs))

    def dispatch(number):
        """每条通过预检的画布只提交一次。"""
        if number not in plans:
            return
        run_id = attempt(
            number,
            "工作流受理失败或未知",
            submit,
            api,
            plans[number],
            partial(record, number),
        )
        if run_id:
            pending[number] = run_id

    def settle(number):
        """核对提交的原回执，保留真实结果供后续训练使用。"""
        if number not in pending:
            return
        result = attempt(
            number,
            "工作流运行或回读失败",
            collect,
            api,
            plans[number],
            pending[number],
            partial(record, number),
        )
        if result:
            results[number] = result

    # 01–05 共用模型配额，限制同时在途的画布数。LAS 和合并无需等待模型。
    for number in plans:
        if number > 5:
            dispatch(number)
    models = [number for number in plans if number <= 5]
    for start in range(0, len(models), 2):
        batch = models[start : start + 2]
        for number in batch:
            dispatch(number)
        for number in batch:
            settle(number)
    for number in pending:
        if number > 5:
            settle(number)
    report(
        "工作流汇总",
        submitted=len(pending),
        completed=len(results),
        failed=sorted(failed),
    )
    require(
        not failed and len(results) == len(jobs), "部分工作流未通过，请按编号检查回执"
    )
    require(len(set(results.values())) == len(jobs), "结果编号重复")
    return [results[n] for n in range(1, len(bindings) + 1)]
