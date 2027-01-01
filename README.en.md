<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">Open-source robotics data pipeline</h2>

<p align="center">
  Connect ROS 2 devices or import recordings. Run AI annotation and quality checks in visual workflows on your own infrastructure.<br>
  Export LeRobot V3 datasets or publish a fixed version for on-demand access through the Python SDK.
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="#sample-data">8 datasets and 11 workflows</a> ·
  <a href="#python-sdk">Python SDK</a> ·
  <a href="prd/developer.md#quickstart">REST API</a> ·
  <a href="README.md">简体中文</a>
</p>

[![Front and wrist views of an SO-101 moving a blue cube into a box, synchronized with four action labels and the gripper position trace](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

<p align="center">
  <a href="#capture-and-standardize-recordings"><strong>Capture &amp; standardize</strong></a> →
  <a href="#build-visual-workflows-for-batch-annotation"><strong>Annotate in batches</strong></a> →
  <a href="#automate-quality-checks-and-review-by-frame"><strong>Review</strong></a> →
  <a href="#export-datasets-or-publish-training-versions"><strong>Deduplicate &amp; publish</strong></a> →
  <a href="#python-sdk"><strong>Load for training</strong></a>
</p>

## Capture and standardize recordings

**Bring recordings from different devices and batches into LeRobot V3.** Use the same workflows for new captures and existing datasets while keeping the original files. PI-LAS converts each directory revision once and reuses the result across jobs.

| Source | How it enters the pipeline |
| --- | --- |
| [ROS 2 devices](prd/hardware-api.md#网关接收-ros-2) | The gateway subscribes to selected topics and aligns camera feeds, joint states, and control commands by time. Register the sealed recording as a shared dataset. |
| [Device API](prd/hardware-api.md#设备通过-http-上传) | Upload chunks with a recording ID and its linked workspace API key. Resume interrupted uploads before the recording expires. |
| [Qiniu Kodo directories](docs/guide.en.md#register-a-dataset-and-preview-recordings) | Read LeRobot V3 directly, or convert MCAP, ROS 2 DB3, ROS 1 bag, and HDF5 in the background. Check the [channel and timing requirements](prd/hardware-api.md#转换为-lerobot-v3). |

**Process a directory as a batch.** In [partition jobs](prd/dataset-architecture-review.md#分区与容量边界), select a parent directory with one recording per immediate subdirectory. Recordings can use different formats. Choose a saved single-input workflow and an export destination to automate registration, conversion, processing, and export. If one partition fails, the others can still deliver their results. Failed partitions retain checkpoints for diagnosis and recovery.

## Build visual workflows for batch annotation

**Build once and reuse the workflow on new batches.** Feed recognized objects into the action timeline operator to generate timestamped actions, then match them against a standard operating procedure (SOP). Inspect intermediate results on the canvas as they arrive. The team gets a shared output dataset once the workflow succeeds.

[![The workflow canvas connects the input dataset to object recognition, action labeling, SOP matching, and a published output dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

- **Analyze cameras in parallel.** Process front and wrist views on separate branches and merge labels by source episode. [Append different batches in a chosen order](docs/guide.en.md#connect-multiple-inputs) while retaining each episode’s origin.
- **Avoid redundant inference.** When you run the full workflow, PI-LAS reuses valid results for each node and episode. Changing a parameter only triggers recomputation of the affected steps.
- **Resume after a failure.** Run history identifies the episode and segment that failed. After a confirmed failure, the initiator can resume unfinished steps if inputs, workflow, and dependencies are unchanged. PI-LAS never automatically resubmits a request whose outcome is unknown.

[Build an annotation workflow](docs/guide.en.md#annotate-a-batch) · [Explore 11 workflow definitions](api/cmd/load-test-data/workflows.json) · [Develop a custom operator](api/service/worknode/README.md)

## Automate quality checks and review by frame

**Focus reviewers on the segments that need attention.** Video prechecks locate issues such as black frames. Annotation checks return a verdict, visual evidence, and suggested edits for each segment. Reviewers can prioritize missing splits, inaccurate descriptions, and cases with insufficient evidence.

[![The built-in quality example pairs circuit board footage with per-segment evidence and a recommendation to split segment 3](docs/images/operators.png)](docs/images/operators.png)

**Review video, joint trajectories, and action labels on a shared timeline.** Jump to a labeled interval, switch cameras, and compare measured states with control commands frame by frame. Save corrected intervals and descriptions as a new dataset while keeping the original recording and previous labels.

[![The annotation workspace shows camera footage, the joint position plot, action intervals, and descriptions together](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

### Operators

Combine **six built-in operators** on the canvas or call them individually from an existing pipeline through the [REST API](prd/developer.md#quickstart). Each operator links to an example output.

| Operator and example output | Output fields | Required service |
| --- | --- | --- |
| [Object recognition](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) | Arm and object identities, contact intervals, and visual evidence | [Video model](prd/developer.md#三个视频标注算子) |
| [Action timeline](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) | Task description, action labels, and start and end times | Video model |
| [SOP timeline](api/service/operator/embodiedcaption/soptimeline/examples/output.json) | Which candidate steps occurred and when | Video model |
| [Annotation quality](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | Per-segment verdicts, evidence, and suggested corrections | [Language model](prd/developer.md#annotation-quality) |
| [Recording precheck](api/service/operator/las/precheck/examples/output.json) | Intervals with video issues such as black frames | [Volcengine LAS](prd/developer.md#las) |
| [Depth estimation](api/service/operator/las/depth/examples/output.json) | Depth outputs, frame count, and frame rate for mono or stereo video | Volcengine LAS |

**Online tests submit real jobs.** Check that you can send the video or URL to the provider and review potential charges.

## Export datasets or publish training versions

**Deliver the same results as files or a version your training code can read.**

- **[Export LeRobot V3](docs/guide.en.md#review-and-export).** Configure separate output storage in Qiniu Kodo. Read annotations from JSONL, load action intervals from Parquet, and verify the files against `_SUCCESS.json`. An interrupted export can verify and reuse matching files on retry.
- **[Publish a training version](prd/vla-training-review.md).** Identify duplicate demonstrations across datasets by source identity and retain annotations from each source. Assign each complete episode to either training or validation so the two sets never share a demonstration.

<p align="center">
  <a href="docs/images/training-setup.webp"><img src="docs/images/training-setup.webp" width="62%" alt="LingBot-VLA configuration with two SO-101 cameras, 16 action steps, and 25% validation"></a>
  <a href="docs/images/training-dedup.webp"><img src="docs/images/training-dedup.webp" width="36%" alt="The duplicate check finds 8 shared demonstrations among 40 inputs, leaving 32 after merging"></a>
</p>

This preflight check identifies **8 duplicates among 40 inputs**. Reserving 25% of the remaining 32 demonstrations for validation yields **24 training and 8 validation episodes**. Publishing fixes the source revisions, annotation digests, split, and action window so the team can use the same version.

### Python SDK

The [Python SDK](sdk/python/README.md) reads the version manifest first, then fetches and caches shards on demand. Training can start without copying the entire dataset. The SDK supports Python, PyTorch batching, input preparation for π0.7, and SO-101 field mapping for LingBot-VLA. You run your own trainer.

Link an [API key](#manage-api-keys) on the published version’s access page to get examples for reading data and integrating your trainer. For local data, use `Dataset.open_lerobot` for original directories or [`Dataset.open_export`](sdk/python/README.md#本地-lerobot-v3) for complete exports with annotations.

<details>
<summary>Read both cameras, joint states, and control commands locally without deploying the workspace</summary>

Run from the repository root with Python 3.10+ and Make. The first download is about 244 MiB.

```sh
make test_data
python -m pip install "./frontend/public/sdk/pilas_dataset-0.3.0-py3-none-any.whl[video]"
```

```python
from pilas_dataset import Dataset

with Dataset.open_lerobot("test_data/clips/so101-d1v2-cube-pick-place-clip") as data:
    frame = data.episode(0).frame(0, cameras=["front", "wrist"])
    print(frame.instruction)
    print("state", frame.state.shape, "action", frame.action.shape)
    print("front", frame.images["front"].shape, "wrist", frame.images["wrist"].shape)
```

```text
Place the blue cube in the box
state (6,) action (6,)
front (480, 854, 3) wrist (480, 640, 3)
```

</details>

## Quick start

[Docker](#self-host-with-docker-compose) · [Sample data](#sample-data) · [Run from source](#run-from-source) · [API keys](#manage-api-keys) · [CLI](#management-commands)

### Self-host with Docker Compose

On a Linux AMD64 server with Docker, Docker Compose v2.30+, Bash and wget, run the installer.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

If you have a checkout, you can run `bash install.sh` at the repository root to install the published images. Follow the prompts to create the first administrator. Sign in at [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login). For a remote server, set up [SSH forwarding or an HTTPS proxy](deploy/README.md#远程访问) first.

### Sample data

[![Four SO-101 recordings of placing a cube, opening a case, putting a pen into a cup, and pushing a box](docs/images/so101-tasks.webp)](deploy/README.md#公开测试数据)

1. Have an administrator configure a writable Qiniu Kodo recording source. With Python 3 installed on the server, run [`pi-las test_data`](deploy/README.md#公开测试数据) to upload the recordings and register **8 datasets and 11 workflows**. Importing the samples runs no operators.
2. **Start without a model.** Open workflow 11 and select the four full datasets following the [input guide](deploy/README.md#公开测试数据). Run all (运行全部) combines eight episodes per task into 32 episodes. To check your own recordings, connect the input directly to the output in a new workflow.
3. **Recreate the action timeline.** Configure a [video-capable model](prd/developer.md#三个视频标注算子), open workflow 01, and select the eight-second cube clip. Check the model and camera, run the workflow, then open the output timeline to review the labels.

The [SO-101 recordings](deploy/README.md#公开测试数据) by lsalomme are licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). We trimmed, resized, and arranged the footage and overlaid measured gripper positions and sample annotations in the replay.

### Run from source

Install Go 1.25, Node.js 24, npm, Make, Docker Compose and FFmpeg with libx264.

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
make config
```

1. Set `POSTGRES_PASSWORD` in `configs/postgres.yaml` and use the same password in `database_url` in `configs/config.yaml`.
2. Fill in `admin.email`, `admin.name` and `admin.password` in `configs/config.yaml`, then run the following commands in order.

```sh
make pg
make migrate
make ui-install
make run
```

Sign in to the [development console](http://127.0.0.1:3000/login). Press `Ctrl+C` to stop the gateway and console. For later sessions, make sure PostgreSQL is running and run `make run`. See the [development and testing guide](docs/development.en.md#local-development).

## Manage API keys

Any active member can create keys under **General (通用) → API Keys**. **The creator and platform administrators see the full key every time they open the page.** They can copy, hide or reveal it again. Other members can see its name and ID and link it to a recording or training version without seeing the secret.

[Device uploads, operator calls and training reads](prd/developer.md#统一-api-key) use workspace API keys. The training page fills in the linked key for authorized viewers. Before sharing or committing an example, choose Use environment variable (改用环境变量) and supply `PILAS_API_KEY` through your secret manager.

<details>
<summary>Upgrade keys and migrate devices</summary>

- **Upgrade existing keys.** Keys stored as digests still work. An administrator can select Show (显示), enter the original key and verify it to enable future viewing. If the original is lost, create a replacement, update callers and resource links, then ask an administrator to delete the old key. Deletion blocks all subsequent requests using that key.
- **Migrate devices.** Previous device-specific credentials expire on upgrade. For an unexpired upload that is waiting or receiving data, link a workspace key and resume via `POST /v1/captures/{recording_id}`. Existing chunks and the original deadline are preserved.

</details>

## Management commands

After installation, run `pi-las` on the server or `./bin/pi-las` in the instance directory. The CLI manages the Docker instance (port `13000`). The development server (port `3000`) uses `make` and has its own database and accounts by default.

<details>
<summary>Show all management commands</summary>

| Command | Purpose |
| --- | --- |
| `pi-las` | Open the management menu |
| `pi-las info` | Show the login URL, instance directory and version |
| `pi-las init-admin` | Create the first administrator without changing existing accounts |
| `pi-las admin` | Reset an existing administrator’s email and password |
| `pi-las test_data` | Download [SO-101 samples](deploy/README.md#公开测试数据) and register 8 datasets and 11 workflows after uploading recordings |
| `pi-las start` | Start services and wait for readiness |
| `pi-las stop` | Stop services and keep the data |
| `pi-las restart` | Restart the gateway and web console |
| `pi-las status` | Show service status |
| `pi-las doctor` | Check configuration, database, service health and disk space |
| `pi-las startup-logs` | Inspect setup, migration and startup logs |
| `pi-las logs` | Show gateway logs |
| `pi-las web-logs` | Show web console logs |
| `pi-las stats` | Show CPU and memory usage |
| `pi-las config` | Show runtime settings with credentials hidden |
| `pi-las backup` | Back up the database, keys and deployment files |
| `pi-las backups` | List local backups |
| `pi-las upgrade` | Back up and upgrade to the latest available build |
| `pi-las reinstall` | Reinstall the current version and keep the data |
| `pi-las uninstall` | Remove services and keep volumes and the CLI |
| `pi-las purge` | **Back up and delete this instance’s data volumes** |
| `pi-las help` | Print the menu and exit |

</details>

Before upgrading to a version that supports viewing full API keys, [refresh the CLI](deploy/README.md#命令行管理), then run `pi-las upgrade`. The upgrade preserves volumes and creates a backup. Restore the database and gateway keys from the same backup.

[Build Docker images locally](deploy/README.md#从源码启动) · [Back up and restore](deploy/README.md#更新备份与恢复)

## Documentation

[User guide](docs/guide.en.md) · [Deployment](deploy/README.md) · [Development and testing](docs/development.en.md) · [API](prd/developer.md) · [Custom operators and workflow nodes](api/service/worknode/README.md) · [MIT License](LICENSE)
