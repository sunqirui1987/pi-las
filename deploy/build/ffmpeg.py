"""为 Linux 运行环境提取已校验的 FFmpeg，不安装 Python 包或媒体开发库。"""

import shutil
import subprocess
import zipfile

from deploy.build import toolchains

PACKAGES = {
    "amd64": {
        "sha256": "4749aa8d7c46c0c194373e97d0dba0b8cee66cd1c4fcea84a91ac37d46f79dc1",
        "wheel": "5d/14/3b70aad546d18016d41ab45f41046ea0ab857a9b353fdf12f3f07a7a6f15/imageio_ffmpeg-0.8.2-py3-none-manylinux_2_28_x86_64.whl",
    },
    "arm64": {
        "sha256": "adc2265a001ea60b92b11898c01e47a4d1f3ff8443d7d5992c8e907dbfe8da92",
        "wheel": "1f/bb/215ed2738b3bc7ecfd2021d6017fcecfdd596615ff2ee4316e04ddd34868/imageio_ffmpeg-0.8.2-py3-none-manylinux_2_28_aarch64.whl",
    },
}


def install(arch):
    """按 Go 架构名选择发行包，在构建阶段试编码以验证 libx264。"""
    packages = PACKAGES[arch]
    wheel = toolchains.fetch(
        "ffmpeg.whl",
        ("https://mirrors.aliyun.com/pypi/packages", "https://pypi.tuna.tsinghua.edu.cn/packages"),
        packages["wheel"],
        packages["sha256"],
    )
    encoder = toolchains.TOOLS / "bin/ffmpeg"
    encoder.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(wheel) as files:
        (binary,) = [n for n in files.namelist() if n.startswith("imageio_ffmpeg/binaries/ffmpeg-")]
        with files.open(binary) as source, encoder.open("wb") as output:
            shutil.copyfileobj(source, output)
    encoder.chmod(0o700)
    subprocess.run(
        [
            encoder,
            "-v",
            "error",
            "-f",
            "lavfi",
            "-i",
            "color=size=32x32",
            "-frames:v",
            "1",
            "-c:v",
            "libx264",
            "-f",
            "null",
            "-",
        ],
        check=True,
    )


if __name__ == "__main__":
    install(toolchains.linux_arch())
