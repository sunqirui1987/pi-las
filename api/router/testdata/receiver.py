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
    if plan["task"] == "gap":
        # 总数和摘要均正确，只有第二路在两条指令之间超过两个采样周期。
        totals = []
        for stream in plan["streams"]:
            data = "".join(
                json.dumps(dict(t_ns=str(t), cdr_base64="AAEAAAAAIEE=")) + "\n"
                for t in (0, 100000000)
            )
            emit(
                plan,
                op="part",
                key=stream["key"],
                seq=0,
                start_ns="0",
                end_ns="100000001",
                samples=2,
                sha256=hashlib.sha256(data.encode()).hexdigest(),
                jsonl=data,
            )
            totals.append(dict(key=stream["key"], parts=1, samples=2))
        emit(plan, op="finish", duration_ns="100000002", streams=totals, gaps=[])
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
        key=plan["streams"][0]["key"],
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
        streams=[{"key": plan["streams"][0]["key"], "parts": 1, "samples": 1}],
        gaps=[],
    )


if __name__ == "__main__":
    main()
