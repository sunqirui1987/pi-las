"""使用工作台 API Key 检查首条示范，按需读取分片。"""

import json
import os
from pathlib import Path

from pilas_dataset import StreamingPlan


def connect():
    """从本地发布清单读取编号，令牌只在运行时取得。"""
    manifest = json.loads(Path("plan.json").read_bytes())
    plan = StreamingPlan(os.environ["PILAS_BASE_URL"], manifest["plan_id"])
    if plan.manifest["revision"] != manifest["revision"]:
        raise ValueError("发布版本不一致")
    return plan


def main():
    """打印划分与第一帧结构，不输出客户样本。"""
    plan = connect()
    for split in ("train", "validation"):
        count = sum(len(s[split]) for s in plan.manifest["sources"])
        print(split, "示范数", count)
        if count:
            example = next(plan.episodes(split))
            print("首条帧数", example.length, "机位", list(example.frame(0).images))


if __name__ == "__main__":
    main()
