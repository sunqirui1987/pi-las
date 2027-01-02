"""仅由独立验收命令启动。保留可追溯的资源编号，不记录请求、样本或私有配置。"""

import argparse
import json
import os
import subprocess
import sys
import tempfile
import uuid
from pathlib import Path

from capture import IMAGE
from gateway import Failure, Gateway, require
from recordings import cloud_inputs, prepare_captures
from training import TRAINING, check_export, check_plan, publish, train_act
from workflows import verify_all


def execute(api, name, work, report, *, testdata=False):
    """先检查运行环境，再导入、采集、运行并从三个独立发布版本取数。"""
    report("环境检查")
    api.health()
    if not api.installed:
        subprocess.run(
            ["docker", "image", "inspect", IMAGE], stdout=subprocess.DEVNULL, check=True
        )
    report("核对七牛实录和登记")
    credentials, bindings, clips, expected = cloud_inputs(
        api.installed, testdata=testdata
    )
    report(
        "七牛实录已回读",
        datasets=8,
        workflows=len(bindings),
        episodes=len(expected),
        frames=11938,
    )
    with api.login(credentials):
        capture_id = prepare_captures(api, bindings, clips, report)
        if testdata:
            return
        results = verify_all(api, bindings, report)
        verify_training(api, name, work, report, results, capture_id, clips, expected)


def verify_training(api, name, work, report, results, capture_id, clips, expected):
    """所有画布回读通过后，逐个验证发布、导出和 ACT 训练。"""
    for number in range(4, 10):
        report("云端结果回读", number=number + 1)
        view = api.call(
            TRAINING + "/preview",
            dict(
                dataset_ids=[results[number]],
                template="python",
                horizon=16,
                validation_percent=0,
            ),
        )
        require(
            not view["issues"] and view["sources"][0]["is_result"],
            "云端结果无法用于训练预检",
        )
    with api.token(name + "-training") as token:
        for label, ids, count in (
            ("采集", [capture_id], 2),
            ("子任务", results[:4], 4),
            ("全量", [results[10]], 32),
        ):
            report("准备发布" + label)
            plan = publish(api, token, name + "-" + label, ids, count, report, work)
            frames, splits = check_plan(
                plan,
                count,
                originals=clips if label == "采集" else None,
                language=label == "子任务",
                expected=expected if label == "全量" else None,
            )
            report(label + "回读通过", episodes=count, frames=frames)
            report(label + "导出和训练")
            root = plan.export_lerobot(work / label)
            groups = sorted(root.glob("group-*")) or [root]
            require(
                all((group / "validation").is_dir() for group in groups),
                "训练分组缺少独立验证示范",
            )
            check_export(groups, splits)
            report(label + "导出一致性核验通过", episodes=count, frames=frames)
            covered = 0
            for number, group in enumerate(groups, 1):
                metrics = train_act(group)
                covered += metrics["train_frames"] + metrics["validation_frames"]
                report(label + " ACT 分组验证", group=number, **metrics)
            require(covered == frames, "ACT 训练和验证没有覆盖全部动作")
            report(label + " ACT 验证通过", groups=len(groups), frames=covered)


def main():
    """按运行编号独立写入报告，只有全部完成且临时授权撤销后才记录成功。"""
    parser = argparse.ArgumentParser(description="PI-LAS 全量实录演示")
    parser.add_argument("--installed", action="store_true")
    parser.add_argument("--testdata", action="store_true")
    options = parser.parse_args()
    if options.testdata:
        print(
            "准备七牛公开实录、设备 API、ROS 2 与 testdata 登记，不调用模型或 LAS。",
            flush=True,
        )
    else:
        print("运行实录工作流、发布训练版本并验收导出数据。", flush=True)
    os.umask(0o077)
    name = "e2e_" + uuid.uuid4().hex[:12]
    directory = Path("data/e2e") / name
    directory.mkdir(mode=0o700, parents=True)
    output = directory / "report.jsonl"
    print("验收记录", output, flush=True)

    def report(stage, **fields):
        """逐阶段落盘，关闭终端也能找回已提交的运行编号。"""
        entry = json.dumps(
            dict(stage=stage, **fields), ensure_ascii=False, allow_nan=False
        )
        with output.open("a", encoding="utf-8") as file:
            print(entry, file=file)
        print(entry, flush=True)

    try:
        with tempfile.TemporaryDirectory(dir=directory) as temp:
            execute(
                Gateway(installed=options.installed),
                name,
                Path(temp).resolve(),
                report,
                testdata=options.testdata,
            )
    except (Exception, KeyboardInterrupt) as exc:
        reason = str(exc) if isinstance(exc, Failure) else type(exc).__name__
        report("未通过", error=reason)
        return 1
    report("testdata 准备完成" if options.testdata else "全部通过")
    return 0


if __name__ == "__main__":
    sys.exit(main())
