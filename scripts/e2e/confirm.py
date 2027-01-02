"""在安装依赖或写入工作台前说明本次验收范围。"""

import sys


def confirm():
    """要求交互确认，禁止无人值守任务意外启动验收。"""
    print(
        "将使用本机开发工作台和七牛存储，导入公开样本、录制两条示范、创建结果和训练版本。"
    )
    print("需要管理员登录，会替换该账号的浏览器会话。预检后会单独确认模型和 LAS 费用。")
    if (
        not sys.stdin.isatty()
        or input("输入 E2E 开始，其他输入取消 > ").strip() != "E2E"
    ):
        raise SystemExit("未确认，未启动真实验收。")


if __name__ == "__main__":
    confirm()
