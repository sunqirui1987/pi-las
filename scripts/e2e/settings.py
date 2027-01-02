"""显式读取实例 .env 的平台连接字段，通过工作台管理员服务同步，禁止执行文件内容。"""

import getpass
import json
import re
import subprocess
import sys
from pathlib import Path

from gateway import Failure, require

ADMIN_KEYS = {"ADMIN_EMAIL", "ADMIN_NAME", "ADMIN_PASSWORD"}
STARTUP_KEYS = {"DATABASE_URL", "LISTEN_ADDRESS", "CONSOLE_ORIGIN"}
FIELDS = (
    "bucket",
    "prefix",
    "s3_endpoint",
    "download_domain",
    "access_key",
    "secret_key",
)
GROUPS = {
    "MODEL": ("base_url", "api_key", "default_model"),
    "LAS": ("default_api_key",),
    "QINIU_RECORDING": FIELDS,
    "QINIU_RESULT": FIELDS,
}


def read_values(path):
    """只接受白名单内的字面量，禁止变量展开。整组缺失时保留平台原设置。"""
    require(not path.is_symlink() and path.is_file(), "请使用本机普通 .env 文件")
    keys = {
        group + "_" + key.upper() for group, fields in GROUPS.items() for key in fields
    }
    keys.update(ADMIN_KEYS | STARTUP_KEYS)
    values = {}
    for line in path.read_text(encoding="utf-8-sig").splitlines():
        name, separator, value = line.strip().removeprefix("export ").partition("=")
        name = name.strip()
        if name not in keys:
            continue
        require(separator and name not in values, f"{name} 格式错误或重复")
        value = value.strip()
        if value.startswith(("'", '"')):
            quoted = re.fullmatch(r"""(['"])(.*?)\1(?:\s+#.*)?""", value)
            require(quoted, f"{name} 引号不完整")
            value = quoted[2]
        else:
            value = re.split(r"\s+#", value, maxsplit=1)[0]
        require("${" not in value and "$(" not in value, f"{name} 需要填写实际值")
        values[name] = value.strip()
    if ADMIN_KEYS.intersection(values):
        require(
            all(values.get(k) for k in ADMIN_KEYS), "管理员邮箱、姓名、密码须同时填写"
        )
    return values


def platform_settings(values):
    """只投影四组平台字段，数据库连接不进入配置命令输入。"""
    result = {}
    for group, fields in GROUPS.items():
        if not any(key.startswith(group + "_") for key in values):
            continue
        body = {k: values.get(group + "_" + k.upper(), "") for k in fields}
        for key, value in body.items():
            if key not in ("download_domain", "default_model"):
                require(value, f"请补全 {group}_{key.upper()}")
        if group.startswith("QINIU_"):
            body["purpose"] = group.removeprefix("QINIU_").lower()
            body["prefix"] = body["prefix"].rstrip("/") + "/"
            require(
                all(
                    part not in ("", ".", "..")
                    for part in body["prefix"][:-1].split("/")
                ),
                "七牛目录无效",
            )
            domain = body["download_domain"].rstrip("/")
            require(group != "QINIU_RESULT" or not domain, "结果存储仅支持 S3 端点")
            if domain and "://" not in domain:
                domain = "https://" + domain
            body["download_domain"] = domain
        if group == "LAS":
            body = {"las_default_api_key": body["default_api_key"]}
        if group == "MODEL":
            body["base_url"] = body["base_url"].rstrip("/")
            require(body["base_url"].startswith("https://"), "模型地址需要 HTTPS")
        result[group] = body
    return result


def login_fields(values):
    """凭证仅交付给本次配置或实录命令，不写入报告。"""
    if "ADMIN_EMAIL" in values:
        email = values["ADMIN_EMAIL"]
        password = values["ADMIN_PASSWORD"]
    else:
        require(
            sys.stdin.isatty(),
            "请配置 ADMIN_EMAIL、ADMIN_NAME 和 ADMIN_PASSWORD，或在终端验证管理员",
        )
        email = input("平台管理员邮箱 > ").strip()
        password = getpass.getpass("管理员密码 > ")
    return dict(email=email, password=password)


def synchronize(values, settings, installed):
    """只通过匿名管道传递本次凭证，不经命令行参数或子进程环境。"""
    if not settings:
        print("未配置平台连接字段，保留工作台设置。")
        return
    credentials = login_fields(values)
    command = ["go", "run", "./api/cmd/configure"]
    if installed:
        command = [
            "docker",
            "compose",
            "run",
            "--rm",
            "--no-deps",
            "-T",
            "api",
            "configure",
            "-config",
            "/config/config.yaml",
        ]
    payload = dict(settings, **credentials)
    subprocess.run(command, input=json.dumps(payload).encode(), check=True)
    print("已核对平台管理配置", "、".join(settings))


def main(installed):
    """源码版初始化本地开发库，安装版使用本实例的现有数据库和网关密钥。"""
    path = Path(".env")
    if not installed and not path.exists() and not path.is_symlink():
        path.touch(mode=0o600, exist_ok=False)
        path.write_bytes(Path(".env.example").read_bytes())
        raise Failure("已创建 .env，请填写数据库和管理员密码后重新执行 make env")
    values = read_values(path)
    settings = platform_settings(values)
    if not installed:
        from environment import initialize

        initialize(values)
    synchronize(values, settings, installed)


if __name__ == "__main__":
    try:
        main(sys.argv[1:] == ["--installed"])
    except Failure as exc:
        raise SystemExit(str(exc)) from None
    except (EOFError, KeyboardInterrupt):
        raise SystemExit("已取消，请核对已完成的配置步骤。") from None
    except Exception as exc:
        raise SystemExit(
            f"初始化中止（{type(exc).__name__}），请检查配置和上方提示。"
        ) from None
