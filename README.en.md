<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">Open-source robotics data pipeline</h2>

<p align="center">
  Bring multi-camera video, joint states, and control commands into a self-hosted workspace for batch annotation and frame-by-frame review.<br>
  Export LeRobot V3 files or publish a fixed dataset version for your training machine to read in Python.
</p>

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="#read-a-sample-locally">Read a sample locally</a> ·
  <a href="docs/guide.en.md">User guide</a> ·
  <a href="sdk/python/README.md">Python SDK</a> ·
  <a href="README.md">简体中文</a>
</p>

[![Front and wrist views of an SO-101 placing a blue cube in a box, synchronized with action labels and the gripper position trace](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

## Quick start

Have a Qiniu Kodo bucket and a LeRobot V3 recording ready. You can use the [public SO-101 clip](#read-a-sample-locally) if you have no recording handy. The first three steps work without a model connection.

### 1. Install and sign in

On Linux AMD64 with Docker, Docker Compose v2.30+, Bash, and wget, run the installer.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

Create an administrator when prompted and open the [PI-LAS workspace](http://127.0.0.1:13000/login). For a remote server, connect through an SSH tunnel. You can also start from source with Docker Compose. See the [deployment guide](deploy/README.md).

### 2. Register and preview a recording

1. Upload the recording directory to Kodo. Keep the relative paths under `meta/`, `data/`, and `videos/`.
2. Under **Platform administration → Storage (平台管理 → 存储管理)**, add a readable recording source (录制来源) and enable one separate Kodo result directory (结果存储) with read and write access. PI-LAS writes workflow results, annotation edits, and published versions there.
3. In **Datasets → New dataset (数据集 → 新建数据集)**, select the cloud directory that directly contains `meta/info.json`, then choose **Create dataset (创建数据集)**. Open an episode and switch cameras to check that video and the state trace play in sync.

You can also register MCAP, DB3, ROS 1 bag, or HDF5 recordings for conversion. To record from a device, open **Data capture (数据采集)**, use ROS 2 or HTTP, and register the sealed recording as a dataset. See the [capture protocol and supported formats](prd/hardware-api.md).

### 3. Run your first workflow

In **Workflows → New workflow (工作流 → 新建工作流)**, choose the dataset on the input node (输入数据集) and connect its output port directly to the output dataset node (输出数据集). Select **Run all (运行全部)**. When the run completes, choose **View result dataset (查看结果数据集)** on the output node and check the recording and any existing annotations. The direct connection preserves existing annotations and lets you verify storage and publication.

### 4. Annotate a batch and review the timeline

Under **Platform administration → Model configuration (平台管理 → 大模型配置)**, configure an OpenAI-compatible service that supports video. On the canvas toolbar, add the action timeline node from **＋ → Work nodes (工作节点)**. Remove the direct connection and connect the three nodes in this order.

```text
Input dataset → Action timeline (动作时序标注) → Output dataset
```

Choose the camera on the action node and select **Run all (运行全部)** to generate action intervals and subtask instructions. Open the result dataset, select an interval to see the corresponding frames, and choose **Edit (编辑)** to update the timing or instruction. Select **Save to cloud (保存到云端)** to update the current dataset.

To identify objects or match standard operating procedures (SOPs), add object recognition (交互物品识别) before the action node or SOP timeline (候选 SOP 时序标注) after it. See the [batch annotation guide](docs/guide.en.md#annotate-a-batch) and [operator reference](docs/operators.md) for model setup, field bindings, and quality checks.

[![The workflow canvas connects object recognition, action labeling, and SOP matching](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

[![Camera footage, joint traces, and action intervals on the same review timeline](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

### 5. Read a published version or export files

- **Read with the SDK.** In **Publish training (发布训练)**, select the reviewed datasets and configure the integration, action window, and validation split. Check deduplication and the quality report, then publish. Create a workspace key under **General → API Keys (通用 → API Keys)**, link it on the version's **Access dataset (调用数据集)** page, and run the sample code on your training machine. The SDK downloads and caches shards on demand. See the [training guide](docs/training.md) and [Python SDK](sdk/python/README.md).
- **Export LeRobot V3 files.** In the dataset details, choose **Storage and access → Export LeRobot files (存储与读取 → 导出 LeRobot 文件)**. When the export completes, read the video, trajectories, and annotations from the destination directory. See the [export guide](docs/guide.en.md#review-and-export).

## Read a sample locally

Run these commands from the repository root with Bash, Python 3, and uv. The first download is about 244 MiB. The sample reads the task instruction, state, action, and both RGB images from the first SO-101 frame. It runs without a workspace or Kodo credentials.

```sh
bash install.sh --download-test-data
uv run --no-project --python 3.12 \
  --with './frontend/public/sdk/pilas_dataset-0.5.0-py3-none-any.whl[video]' python - <<'PY'
from pilas_dataset import Dataset

with Dataset.open_lerobot("test_data/clips/so101-d1v2-cube-pick-place-clip") as dataset:
    frame = dataset.episode(0).frame(0, cameras=["front", "wrist"])
    print(frame.instruction)
    print("state", frame.state.shape, "action", frame.action.shape)
    print("front", frame.images["front"].shape, "wrist", frame.images["wrist"].shape)
PY
```

```text
Place the blue cube in the box
state (6,) action (6,)
front (480, 854, 3) wrist (480, 640, 3)
```

To use this clip in the workspace, upload `test_data/clips/so101-d1v2-cube-pick-place-clip/` and continue from [registration](#2-register-and-preview-a-recording).

## Further guides

| Task                                                   | Guide                                                                                                                                                          |
| ------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Try a single operator in the workspace                 | [Operators and annotation examples](docs/guide.en.md#operators)                                                                                                |
| Submit operator jobs from your application             | [REST API submit and poll example](prd/developer.md#quickstart)                                                                                                |
| Process cloud directories in batches or combine inputs | [Partitioned jobs](docs/engineering/datasets.md#分区与容量边界) · [Multiple inputs](docs/workflows/multi-input.md)                                             |
| Run the complete pipeline with public samples          | [Installed instance with `pi-las demo`](deploy/README.md#公开测试数据) · [Source checkout with `make demo`](docs/development.en.md#live-pipeline-verification) |
| Develop PI-LAS or extend the operators                 | [Development](docs/development.en.md) · [Workflow nodes](api/service/worknode/README.md) · [System design](prd/README.md)                                      |

[MIT license](LICENSE)

<sub>Demo footage adapted from lsalomme’s <a href="deploy/README.md#公开测试数据">SO-101 recordings</a> under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>. Clips were trimmed, resized, and arranged with measured trajectories and action labels.</sub>
