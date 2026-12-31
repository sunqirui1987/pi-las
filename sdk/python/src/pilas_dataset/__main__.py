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
    args = parser.parse_args()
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
