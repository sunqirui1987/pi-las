"""将 SO-101 正面、腕部双机位示范按计划分别写为独立训练和验证根。"""

import argparse
import json
import tempfile
from pathlib import Path

from check_data import connect
from pilas_dataset import lingbot_input

CAMERAS = ["observation.images.front", "observation.images.wrist"]


def mapping():
    """示例明确使用绝对位置，实际训练前必须与采集控制模式核对。"""
    result = {
        "images": [
            {"observation.images.camera_top": {"origin_keys": CAMERAS[0]}},
            {"observation.images.camera_wrist_left": {"origin_keys": CAMERAS[1]}},
        ]
    }
    for section, field in [("states", "observation.state"), ("actions", "action")]:
        result[section] = []
        for joint, start, end in [("arm.position", 0, 5), ("effector.position", 5, 6)]:
            config = {"origin_keys": [{field: {"start": start, "end": end}}]}
            if section == "actions":
                config["subtract_state"] = False
            result[section].append({field + "." + joint: config})
    return result


def main():
    """默认试读首个窗口。显式转换时原子生成配置和数据根。"""
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--convert", action="store_true", help="完整转换到本地，需预留磁盘"
    )
    parser.add_argument("--use-subtasks", action="store_true")
    args = parser.parse_args()
    if args.convert and args.use_subtasks:
        parser.error("导出会保留时间线，请在训练加载器启用子任务指令")
    if not args.convert:
        sample = lingbot_input(
            next(connect().windows(use_subtasks=args.use_subtasks, tail="pad"))
        )
        print("灵波字段与形状", {k: v.shape for k, v in sample.items() if k != "task"})
        return
    target = Path("lingbot-data")
    if target.exists():
        raise FileExistsError("请先移走已有 lingbot-data 目录")
    plan = connect()
    with tempfile.TemporaryDirectory(dir=".") as temp:
        root = plan.export_lerobot(Path(temp) / "data")
        (root / "pilas_so101.yaml").write_text(
            json.dumps(mapping(), indent=2), encoding="utf-8"
        )
        root.rename(target)
    print(
        "请核对 pilas_so101.yaml 和本地训练配置，再用目标训练器在 train 目录计算归一化统计。"
    )


if __name__ == "__main__":
    main()
