"""使用工作台发布编号检查第一条样本，避免误下载整个数据集。"""

import argparse
import getpass
import os

from .remote import StreamingPlan


def main():
    """在交互终端隐藏输入，命令行参数不接受访问令牌。"""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--plan", required=True)
    parser.add_argument("--cache", default="~/.cache/pi-las")
    parser.add_argument("--cache-gib", type=int, default=4)
    parser.add_argument("--examples", help="另存模板与清单到新目录")
    parser.add_argument(
        "--export-lerobot", help="将本次发布导出为本地 LeRobot V3 数据集"
    )
    parser.add_argument(
        "--use-subtasks", action="store_true", help="在动作窗口中加入当前子任务"
    )
    parser.add_argument("--group", type=int, help="多组数据需选择一个组号")
    parser.add_argument("--tail", choices=("drop", "pad"), default="drop")
    args = parser.parse_args()
    if args.export_lerobot and args.use_subtasks:
        parser.error("标准导出始终保留总任务和分段，请在训练时设置 use_subtasks=True")
    token = os.getenv("PILAS_API_KEY") or getpass.getpass(
        "工作台 API Key（隐藏输入）: "
    )
    plan = StreamingPlan(
        args.url,
        args.plan,
        api_key=token,
        cache=args.cache,
        cache_bytes=args.cache_gib << 30,
    )
    if args.examples:
        plan.examples(args.examples)
    if args.export_lerobot:
        plan.export_lerobot(args.export_lerobot)
        print("LeRobot V3 导出并校验成功")
        return
    if args.use_subtasks:
        options = {"group": args.group, "tail": args.tail, "use_subtasks": True}
        counts = plan.window_counts(**options)
        print("可用窗口", counts["available"], "尾部跳过", counts["dropped"])
        if not counts["available"]:
            raise ValueError(
                "没有可用窗口，请缩短动作步数或在支持掩码时使用 --tail pad"
            )
        return
    if plan.manifest["template"] == "python":
        frame = next(plan.episodes()).frame(0)
        print("读取成功，机位", list(frame.images))
        return
    sample = next(plan.windows(), None)
    if sample is None:
        raise ValueError("没有完整动作窗口，请调整动作步数")
    print(
        "读取成功，机位",
        list(sample.images),
        "状态",
        sample.state.shape,
        "动作",
        sample.actions.shape,
    )


if __name__ == "__main__":
    main()
