"""将同一版本的公开 Compose 文件嵌入安装脚本，部署机只需要 Bash 和 Docker。"""

from pathlib import Path
import re
import sys

SOURCE = Path(__file__).resolve().parent
# 只打包具名公开文件，禁止遍历可能含有实际管理员配置的目录。
PUBLIC_FILES = (
    "compose.yaml",
    "config.example.yaml",
    "init-db.sql",
    "prepare.sh",
    "admin.sh",
    "initial/config.example.yaml",
)


def installer(repository: str, version: str) -> str:
    """校验发布标识并生成可审阅的脚本，所有文件使用带引号的 heredoc 原样写入。"""
    if not re.fullmatch(r"[a-z0-9-]+/[a-z0-9._-]+", repository):
        raise ValueError("镜像仓库名无效")
    release = re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?", version)
    commit = re.fullmatch(r"sha-[0-9a-f]{40}", version)
    if not release and not commit:
        raise ValueError("版本标签无效")
    files = {
        ".env": f"PILAS_REGISTRY=ghcr.io/{repository}\nPILAS_TAG={version}\n",
    }
    for name in PUBLIC_FILES:
        target = "docker-compose.yml" if name == "compose.yaml" else name
        files[target] = (SOURCE / name).read_text(encoding="utf-8")

    # 与仓库入口共用安装和启动逻辑，仅将在线下载函数替换为固定版本的公开文件。
    entry = (SOURCE.parents[1] / "install.sh").read_text(encoding="utf-8")
    script = entry[: entry.index("\nwrite_release_files() {")]
    script = script.replace(
        "readonly repository=sunqirui1987/pi-las", f"readonly repository={repository}"
    )
    script += "\nwrite_release_files() {\n"
    for name, content in files.items():
        if "PILAS_FILE" in content.splitlines() or not content.endswith("\n"):
            raise ValueError(f"部署文件的分隔符或换行不合法：{name}")
        script += f"    cat > {name} <<'PILAS_FILE'\n{content}PILAS_FILE\n"
    # 管道传输中断时不执行安装。外层代码块闭合后才调用入口并传递参数。
    return script + '}\n\n{\n    install_pilas "$@"\n}\n'


if __name__ == "__main__":
    sys.stdout.write(installer(sys.argv[1].lower(), sys.argv[2]))
