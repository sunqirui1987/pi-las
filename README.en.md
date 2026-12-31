<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<p align="center">
  <strong>Open-source annotation workspace for robotics</strong><br>
  Capture multi-camera recordings, label and review actions, then export LeRobot V3 datasets or publish them for training.
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center">
  <a href="#why-pi-las">Why PI-LAS</a> ·
  <a href="#self-host-with-docker-compose">Docker</a> ·
  <a href="#run-from-source">Run from source</a> ·
  <a href="#management-commands">CLI</a> ·
  <a href="#running-a-workflow">Workflows</a> ·
  <a href="#capture-and-training">Capture and training</a> ·
  <a href="#manage-api-keys">API Keys</a> ·
  <a href="prd/developer.md#quickstart">API</a> ·
  <a href="README.md">简体中文</a>
</p>

[![The SO-101 moves a blue cube toward an orange box. The joint plot shows frame 120, and the timeline highlights Move.](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

This eight-second SO-101 recording has four labeled actions — **Reach, Pick, Move, and Release**. Select **Move (3–5 seconds)** and step through the video alongside the joint position plot to check when the gripper starts moving and when it reaches the box.

## Why PI-LAS

Preparing multi-camera recordings for robot training involves finding action boundaries, reviewing labels, and matching every annotation to its source episode. PI-LAS keeps these steps in one workspace.

- **Standardize recordings.** Register LeRobot V3, MCAP, ROS 2 DB3, ROS 1 bag or HDF5 directories. PI-LAS converts raw recordings to LeRobot V3 for reuse across workflows. Check [channel and timing requirements](prd/hardware-api.md#转换为-lerobot-v3).
- **Draft annotations in batches.** Connect object recognition, action labeling, and procedure matching on the canvas. A video model processes each episode, and your team can reuse the workflow on the next batch.
- **Review against the video.** Jump to an action on the timeline, switch camera views, and adjust the interval or description. Save edits as a new dataset while keeping the original recordings and previous labels.
- **Use the results in training scripts.** LeRobot V3 exports keep annotations aligned with their source episodes. Read annotations line by line from JSONL or load each episode’s action intervals from Parquet.

## Quick start

### Self-host with Docker Compose

On a Linux AMD64 server with Docker, Docker Compose v2.30+, Bash and wget, run the installer.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

If you have a checkout, you can run `bash install.sh` at the repository root to install the published images. Follow the prompts to create the first administrator. Sign in at [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login). For a remote server, set up [SSH forwarding or an HTTPS proxy](deploy/README.md#远程访问) first.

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

## Management commands

After installation, run `pi-las` on the server or `./bin/pi-las` in the instance directory. The CLI manages the Docker instance (port `13000`). The development server (port `3000`) uses `make` and has its own database and accounts by default.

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

Before upgrading to a version that supports viewing full API keys, [refresh the CLI](deploy/README.md#命令行管理), then run `pi-las upgrade`. The upgrade preserves volumes and creates a backup. Restore the database and gateway keys from the same backup.

[Build Docker images locally](deploy/README.md#从源码启动) · [Back up and restore](deploy/README.md#更新备份与恢复)

## Running a workflow

This workflow produced the annotations above. Three operators identify the blue cube, split the recording into actions, and match them to the expected steps. Open the output dataset on the right to review the result.

[![PI-LAS workflow connecting an input dataset to object recognition, action labeling, SOP matching, and an output dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

1. **Start with a small batch.** As administrator, configure a Qiniu Kodo recording source in storage settings (存储管理). In Datasets (数据集), register the LeRobot V3 directory that directly contains `meta/info.json` and [preview an episode](docs/guide.en.md#register-a-dataset-and-preview-recordings).
2. **Check the input.** Create a workflow, connect the input dataset directly to the output dataset, select the registered dataset, and choose Run all (运行全部). Open the new dataset from the output node. You should see the original recordings and existing labels. This step calls no model and adds no annotations.
3. **Label the batch.** Have the administrator configure a [video-capable model](prd/developer.md#三个视频标注算子). Insert Object recognition → Action timeline between the input and output. Choose a camera, pass the object list to the action node, and run the workflow again. To [match actions to a list of instructions](docs/guide.en.md#annotate-a-batch), add the SOP timeline node.
4. **Review and export.** Check action boundaries against the video, make corrections, and choose Save as new dataset (保存为新数据集). Once the administrator configures a separate output location, [export to Kodo](docs/guide.en.md#review-and-export). Use `_SUCCESS.json` to verify the exported files.

## Capture and training

1. **Record data.** In Data capture (数据采集), choose ROS 2 or [API upload](prd/hardware-api.md). For uploads, create a recording and select a workspace API key. The device sends chunks using the recording ID and that key. Once the recording is sealed, register it as a shared dataset.
2. **Publish a version.** In Publish training data (发布训练), select ready datasets and a template. Review duplicate episodes, quality and the train/validation split. Publish the version and link an API key on its access page (调用数据集).
3. **Read the first episode.** Install the [Python SDK](sdk/python/README.md) on the training machine and run the example from the access page. The SDK fetches shards on demand. Examples cover Python, input preparation for π0.7 and SO-101 mapping for LingBot-VLA. Training runs in your own environment.

## Manage API keys

Any active member can create keys under **General (通用) → API Keys**. **The creator and platform administrators see the full key every time they open the page.** They can copy, hide or reveal it again. Other members can see its name and ID and link it to a recording or training version without seeing the secret.

- **Use a key.** [Device uploads, operator calls and training reads](prd/developer.md#统一-api-key) use workspace API keys. The training page fills in the linked key for authorized viewers. Before sharing or committing an example, choose Use environment variable (改用环境变量) and supply `PILAS_API_KEY` through your secret manager.
- **Upgrade existing keys.** Keys stored as digests still work. An administrator can select Show (显示), enter the original key and verify it to enable future viewing. If the original is lost, create a replacement, update callers and resource links, then ask an administrator to delete the old key. Deletion blocks all subsequent requests using that key.
- **Migrate devices.** Previous device-specific credentials expire on upgrade. For an unexpired upload that is waiting or receiving data, link a workspace key and resume via `POST /v1/captures/{recording_id}`. Existing chunks and the original deadline are preserved.

## Operators

All six built-in operators can run in workflows or through the [API](prd/developer.md#quickstart). Select an operator below to inspect its sample output. **Online tests submit real jobs** that may send video or links to the configured service and incur charges.

| Task                                                    | Operators and sample outputs                                                                                                                                                                                                                                                            | Required service                                 |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ |
| Identify objects, label actions, and match instructions | [Object recognition](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) · [Action timeline](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) · [SOP timeline](api/service/operator/embodiedcaption/soptimeline/examples/output.json) | [Video model](prd/developer.md#三个视频标注算子) |
| Find segments that need splitting or review             | [Annotation quality check](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)                                                                                                                                                                 | [Model](prd/developer.md#annotation-quality)     |
| Detect video anomalies and extract depth                | [Recording precheck](api/service/operator/las/precheck/examples/output.json) · [Depth estimation](api/service/operator/las/depth/examples/output.json)                                                                                                                                  | [Volcengine LAS](prd/developer.md#las)           |

[![Operator catalog with sample media, online tests, and API instructions](docs/images/operators.png)](docs/images/operators.png)

## Documentation

[User guide](docs/guide.en.md) · [Deployment](deploy/README.md) · [Development and testing](docs/development.en.md) · [API](prd/developer.md) · [Custom operators and workflow nodes](api/service/worknode/README.md) · [MIT License](LICENSE)
