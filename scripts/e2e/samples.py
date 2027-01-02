"""从固定 SO-101 发布包构建本地索引。只保存校验信息，视频始终复用原件。"""

import hashlib
import json
import os
import tempfile
from pathlib import Path

import av
import numpy as np
from pilas_dataset import Dataset

from gateway import Failure, require

MANIFEST_SHA256 = "f7aec49ceae16bc08b0e87b5b27d149a21c2602b2cae4df552090781ed7972d6"
INDEX = Path("data/testdata/index.json")


def verify_files(root):
    """先认证清单本身，再读取清单内的文件。拒绝链接、额外分片和残缺下载。"""
    manifest = root / "SHA256SUMS"
    require(not root.is_symlink() and not manifest.is_symlink(), "样例目录或清单是链接")
    raw = manifest.read_bytes()
    require(hashlib.sha256(raw).hexdigest() == MANIFEST_SHA256, "样例发布清单不匹配")
    expected = {}
    for line in raw.decode().splitlines():
        digest, name = line.split("  ", 1)
        expected[root / name] = digest
    for path in root.rglob("*"):
        require(not path.is_symlink(), "样例中存在链接")
        if path == manifest or path.is_dir():
            continue
        require(path.is_file() and path in expected, "样例中存在未登记文件")
        with path.open("rb") as source:
            digest = hashlib.file_digest(source, "sha256").hexdigest()
        require(digest == expected.pop(path), "样例文件与发布版本不一致")
    require(not expected, "样例文件缺失")


def fingerprint(episode):
    """以每帧任务文本和六轴轨迹识别示范，允许发布后分区和任务编号改变。"""
    states, actions, tasks = episode.trajectory()
    digest = hashlib.sha256()
    for array in (states, actions):
        require(
            array.shape == (episode.length, 6) and np.isfinite(array).all(),
            "样例轨迹维度或数值无效",
        )
        digest.update(array.astype("<f4", copy=False).tobytes())
    labels = [episode.recording.tasks[i] for i in tasks]
    digest.update(json.dumps(labels, ensure_ascii=False).encode())
    return digest.hexdigest()


def inspect_dataset(root, item):
    """校验所有示范和两个机位的实际可解码帧数，短片单独计数。"""
    folder = root / item["path"]
    with Dataset.open_lerobot(folder) as data:
        require(len(data) == item["episodes"], "示范数不匹配")
        frames = sum(e.length for e in data.episodes)
        require(frames == item["frames"], "轨迹帧数不匹配")
        hashes = [fingerprint(e) for e in data.episodes]
    for camera in ("front", "wrist"):
        count = 0
        for path in (folder / "videos" / ("observation.images." + camera)).rglob(
            "*.mp4"
        ):
            with av.open(str(path)) as container:
                count += sum(1 for _ in container.decode(video=0))
        require(count == frames, "双机位视频与轨迹长度不一致")
    return dict(path=item["path"], frames=frames, fingerprints=hashes)


def build(root=Path("test_data"), output=INDEX):
    """按固定目录清单确定两路回放来源，全部通过才原子替换索引。"""
    verify_files(root)
    catalog = json.loads((root / "catalog-v1.json").read_bytes())
    items = [inspect_dataset(root, item) for item in catalog["datasets"]]
    clips = [item for item in items if item["path"].startswith("clips/")]
    full = [item for item in items if item["path"].startswith("episodes/")]
    total = sum(item["frames"] for item in full)
    require(len(clips) == len(full) == 4 and total == 11938, "实录目录不完整")
    index = dict(
        manifest=MANIFEST_SHA256,
        datasets=items,
        device=clips[0]["path"],
        ros=clips[2]["path"],
        full_frames=total,
    )
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as staging:
        path = Path(staging) / "index.json"
        path.write_text(json.dumps(index, indent=2) + "\n", encoding="utf-8")
        os.replace(path, output)
    print(
        f"实录核验通过，32 条完整示范共 {total} 帧，另有 4 条短片共 960 帧，双机位均已解码。",
        flush=True,
    )
    return index


if __name__ == "__main__":
    try:
        build()
    except Failure as exc:
        raise SystemExit(str(exc)) from None
    except Exception as exc:
        raise SystemExit(
            f"样例构建失败（{type(exc).__name__}），请核对发布包和依赖。"
        ) from None
