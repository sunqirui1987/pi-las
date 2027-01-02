"""仅由独立验收命令启动。保留可追溯的资源编号，不记录请求、样本或私有配置。"""

import argparse
import json
import os
import subprocess
import sys
import tempfile
import uuid
from pathlib import Path

from capture import IMAGE, record, sample, upload
from gateway import Failure, Gateway, require
from samples import build
from training import TRAINING, check_plan, publish, train_act
from workflows import install, verify_all


def execute(api, name, work, report):
    """先检查运行环境，再导入、采集、运行并从三个独立发布版本取数。"""
    report("环境检查")
    api.health()
    if not api.installed:
        subprocess.run(
            ["docker", "image", "inspect", IMAGE], stdout=subprocess.DEVNULL, check=True
        )
    report("校验完整实录与双机位")
    index = build()
    expected = [
        digest
        for item in index["datasets"]
        if item["path"].startswith("episodes/")
        for digest in item["fingerprints"]
    ]
    first = sample(Path("test_data") / index["device"])
    second = sample(Path("test_data") / index["ros"])
    report("导入公开样例", episodes=len(expected), frames=index["full_frames"])
    bindings = install(work, installed=api.installed)
    report("样例已就绪", datasets=8, workflows=len(bindings))
    with api.login():
        report("设备 API 分片上传")
        with api.token(name + "-capture") as token:
            device = upload(api, token, name, first, report)
        report("ROS 2 实录回放")
        ros = record(api, name, second, report)
        capture_id, results = verify_all(api, bindings, [device, ros], report)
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
                frames = check_plan(
                    plan,
                    count,
                    originals=(first, second) if label == "采集" else None,
                    language=label == "子任务",
                    expected=expected if label == "全量" else None,
                )
                report(label + "回读通过", episodes=count, frames=frames)
                report(label + "导出和训练")
                root = plan.export_lerobot(work / label)
                groups = sorted(root.glob("group-*")) or [root]
                covered = 0
                for number, group in enumerate(groups, 1):
                    require((group / "validation").is_dir(), "训练分组缺少独立验证示范")
                    metrics = train_act(group)
                    covered += metrics["train_frames"] + metrics["validation_frames"]
                    report(label + " ACT 分组验证", group=number, **metrics)
                require(covered == frames, "ACT 训练和验证没有覆盖全部动作")
                report(label + " ACT 验证通过", groups=len(groups), frames=covered)


def main():
    """按运行编号独立写入报告，只有全部完成且临时授权撤销后才记录成功。"""
    require(sys.stdin.isatty(), "需要交互终端")
    parser = argparse.ArgumentParser(description="PI-LAS 全量实录演示")
    parser.add_argument("--installed", action="store_true")
    options = parser.parse_args()
    print(
        "本轮将上传公开实录至七牛，运行工作流、调用模型和 LAS 并发布训练版本，可能计费。",
        flush=True,
    )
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
                Gateway(installed=options.installed), name, Path(temp).resolve(), report
            )
    except (Exception, KeyboardInterrupt) as exc:
        reason = str(exc) if isinstance(exc, Failure) else type(exc).__name__
        report("未通过", error=reason)
        return 1
    report("全部通过")
    return 0


if __name__ == "__main__":
    sys.exit(main())
