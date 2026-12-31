#!/usr/bin/env python3
"""代替 ROS 容器产生合成温度消息，保留网关实际的管道、退出码和停止语义。"""

import hashlib
import json
import sys


def emit(plan, **data):
    """将单个事件与网关交付的录制编号绑定。"""
    print(json.dumps({"capture_id": plan["capture_id"], **data}), flush=True)


def main():
    """通过计划区分正常排空、空话题、进程提前退出和不完整的结束清单。"""
    plan = json.loads(sys.stdin.readline())
    if "ROS_DOMAIN_ID=37" not in sys.argv or "--pull=never" not in sys.argv:
        raise SystemExit(1)
    plan.pop("seconds")
    print(json.dumps(plan), flush=True)
    if plan["task"] == "empty":
        raise SystemExit(3)
    if plan["task"] == "early":
        return
    if plan["task"] == "invalid":
        emit(plan, op="finish", streams=[], gaps=[])
        return

    # 网关收到停止请求后关闭输入。此时仍应能上传尾片，随后提交真实的样本总数。
    sys.stdin.read()
    row = '{"t_ns":"0","cdr_base64":"AAEAAAAAIEE="}\n'
    emit(
        plan,
        op="part",
        key="ros_0",
        seq=0,
        start_ns="0",
        end_ns="1",
        samples=1,
        sha256=hashlib.sha256(row.encode()).hexdigest(),
        jsonl=row,
    )
    emit(
        plan,
        op="finish",
        duration_ns="1000000000",
        streams=[{"key": "ros_0", "parts": 1, "samples": 1}],
        gaps=[],
    )


if __name__ == "__main__":
    main()
