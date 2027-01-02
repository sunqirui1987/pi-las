"""逐个预检和运行本次导入的内置画布，不重复提交失败或状态未知的任务。"""

import json
import subprocess
from functools import partial
from pathlib import Path

import requests

from gateway import Failure, code, poll, require

# 前八条各使用一个短片，九至十一条追加完整录制。最后复用第九条连接两路新采集。
EPISODES = (1, 1, 1, 1, 1, 1, 1, 1, 16, 16, 32)
SUBMISSIONS = (3, 2, 2, 1, 2, 1, 1, 2, 0, 0, 0)


def install(directory, *, installed):
    """使用导入命令返回的实际编号和修订，避免同名误选或复用旧运行。"""
    path = directory / "bindings.json"
    if installed:
        # 临时目录仅宿主操作者能进入。只挂载空的回执文件供非特权容器回填。
        path.touch(exist_ok=False)
        path.chmod(0o622)
        command = [
            "docker",
            "compose",
            "run",
            "--rm",
            "--no-deps",
            "--volume",
            f"{Path.cwd() / 'test_data'}:/samples:ro",
            "--volume",
            f"{path}:/bindings.json:rw",
            "api",
            "sh",
            "-ec",
            "load-test-data -bindings /tmp/bindings.json\ncat /tmp/bindings.json > /bindings.json",
        ]
    else:
        command = [
            "go",
            "run",
            "./api/cmd/load-test-data",
            "-config",
            "configs/config.yaml",
            "-samples",
            "test_data",
            "-bindings",
            str(path),
        ]
    subprocess.run(command, check=True)
    items = json.loads(path.read_bytes())
    require(
        len(items) == len(EPISODES) == len({x["workflow_id"] for x in items}),
        "工作流登记不完整",
    )
    datasets = {x["dataset_id"] for x in items}
    for x in items:
        datasets.update(x["inputs"].values())
    require(len(datasets) == 8, "未覆盖全部八个样例数据集")
    return items


def prepare(api, binding, count, limit):
    """预检所有输入和外发规模，固定受理摘要，避免提交时配置或输入已变化。"""
    request = dict(binding)
    path = "/internal/workflows/" + request.pop("workflow_id")
    view = api.call(path + "/preflight", request)
    if not view["runnable"]:
        issues = ", ".join(code(i["code"]) for i in view["issues"])
        raise Failure("工作流预检被阻止 " + issues)
    require(view["episodes"] == count, "预检示范数量不一致")
    require(
        view["max_submissions"] == limit and view["reused_steps"] == 0,
        "实际外发次数或复用步骤不符合本轮预期",
    )
    require(view.get("basis"), "预检缺少受理摘要")
    return path, dict(request, basis=view["basis"]), view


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
        and receipt["input_dataset_id"] == request["dataset_id"],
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
    path, request, view = prepared
    receipt = api.call(path + "/runs", request)
    run_id = receipt["run_id"]
    report("工作流受理", run=run_id, submissions=view["max_submissions"])
    return run_id


def verify_all(api, bindings, captured, report):
    """预检后提交所有符合预期的独立任务。编号 0 沿用第九条画布合并采集。"""
    pending = {}
    failed = []
    results = {}
    plans = {}
    jobs = dict(enumerate(bindings, 1))
    jobs[0] = dict(bindings[8], dataset_id=captured[0], inputs={"d3": captured[1]})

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
        ) as exc:
            failed.append(number)
            reason = str(exc) if isinstance(exc, Failure) else type(exc).__name__
            record(number, stage, error=reason)
            return None

    for number, binding in jobs.items():
        record(number, "工作流预检")
        count, limit = (
            (EPISODES[number - 1], SUBMISSIONS[number - 1]) if number else (2, 0)
        )
        plan = attempt(number, "工作流预检失败", prepare, api, binding, count, limit)
        if plan:
            plans[number] = plan
    require(plans, "没有通过预检的工作流")
    model = sum(plan[2]["max_submissions"] for n, plan in plans.items() if 1 <= n <= 5)
    lake = sum(plan[2]["max_submissions"] for n, plan in plans.items() if 6 <= n <= 8)
    print(f"本轮通过预检 {len(plans)}/12，将逐条提交。编号 0 为采集合并。")
    print(
        f"公开短片、任务和上游标注将发送至已配置的视频模型和 LAS，最多 {model} 次模型提交、{lake} 次 LAS 提交，可能计费。"
    )

    def dispatch(number):
        """请求结果未知时不补发，避免触发重复费用。"""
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

    for number in range(1, len(bindings) + 1):
        dispatch(number)
    # 同一发起人的同一画布不允许并发，先结算第九条再合并两路采集。
    settle(9)
    dispatch(0)
    for number in pending:
        if number != 9:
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
    return results[0], [results[n] for n in range(1, len(bindings) + 1)]
