"""从仓库内的合成积木录制生成带动作区间的 LeRobot V3 示例。"""

import json
from pathlib import Path
import shutil
from tempfile import TemporaryDirectory

import pyarrow as pa
import pyarrow.parquet as pq


DATA = Path(__file__).resolve().parents[1] / "data"
FIXTURES = DATA.parent / "api/router/testdata"
ACTIONS = {"approach": "接近", "grasp": "抓取", "transport": "搬运", "release": "放下"}
INDEX = Path("meta/episodes/chunk-000/file-000.parquet")


def build():
    """只追加分段列，保留原视频和轨迹；目标存在时拒绝覆盖。"""
    parent = DATA / "input"
    parent.mkdir(parents=True, exist_ok=True)
    destination = parent / "action-segments-demo"
    if destination.exists() or destination.is_symlink():
        raise SystemExit(f"目录已存在：{destination}")

    reference = FIXTURES / "embodied-caption-demo.expected.json"
    labels = json.loads(reference.read_text(encoding="utf-8"))["episodes"]
    by_episode = {entry["episode_index"]: entry["segments"] for entry in labels}
    table = pq.read_table(FIXTURES / "embodied-caption-demo" / INDEX)
    encoded = []
    for episode in table["episode_index"].to_pylist():
        segments = []
        for action in by_episode[episode]:
            segments.append({
                "start": action["start"],
                "end": action["end"],
                "skill": action["skill"],
                "description": ACTIONS[action["skill"]] + action["object"],
            })
        encoded.append(json.dumps(segments, ensure_ascii=False, separators=(",", ":")))

    annotated = table.append_column("pi_las/action_segments", pa.array(encoded, type=pa.string()))
    with TemporaryDirectory(prefix=".action-segments-", dir=parent) as staging:
        recording = Path(staging) / destination.name
        shutil.copytree(FIXTURES / "embodied-caption-demo", recording)
        pq.write_table(annotated, recording / INDEX)
        recording.rename(destination)
    print(destination)


if __name__ == "__main__":
    build()
