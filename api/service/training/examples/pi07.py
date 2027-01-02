"""π0.7 数据准备示例，输出 PI-LAS 中间字段，训练器另行提供。"""

import argparse

from check_data import connect
from pilas_dataset import pi07_input


def main():
    """检查一个样本的多视角图像、状态和动作形状，不输出指令正文。"""
    parser = argparse.ArgumentParser()
    parser.add_argument("--use-subtasks", action="store_true")
    args = parser.parse_args()
    item = pi07_input(
        next(connect().windows(use_subtasks=args.use_subtasks, tail="pad"))
    )
    print("机位", {key: image.shape for key, image in item["images"].items()})
    print(
        "关节状态",
        item["state"].shape,
        "动作",
        item["actions"].shape,
        "有效步",
        item["action_mask"].sum(),
    )


if __name__ == "__main__":
    main()
