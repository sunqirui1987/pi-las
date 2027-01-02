<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">Open-source robotics data pipeline</h2>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="Docker build status"></a>
  <a href="https://github.com/sunqirui1987/pi-las/releases"><img src="https://img.shields.io/github/v/release/sunqirui1987/pi-las.svg?label=release&amp;logo=github" alt="GitHub Releases"></a>
  <a href="https://pkg.go.dev/github.com/sunqirui1987/pi-las#section-directories"><img src="https://pkg.go.dev/badge/github.com/sunqirui1987/pi-las.svg" alt="GoDoc"></a>
  <a href="docs/benchmark.md"><img src="https://img.shields.io/badge/benchmark-LeRobot_V3-yellowgreen" alt="LeRobot V3 benchmark"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Code coverage"></a>
</p>

<p align="center">
  Bring multi-camera video, joint states, and control commands into a self-hosted workspace for batch annotation and frame-by-frame review.<br>
  Export LeRobot V3 files or publish a fixed dataset version for your training machine to read in Python.
</p>

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="#develop-from-source"><strong>Develop from source</strong></a> ·
  <a href="README.md">简体中文</a>
</p>

[![Front and wrist views of an SO-101 placing a blue cube in a box, synchronized with action labels and the gripper position trace](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

## Quick start

### Install and sign in

On a Linux AMD64 host, install Docker, Docker Compose v2.30+, Bash, and wget. Run the installer in the parent directory where you want it to create `./pi-las/` and start the services.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

Create an administrator account when prompted. After installation, run these commands on the same host.

```sh
pi-las          # List management commands
pi-las info     # Check the login URL, version, and service status
```

Sign in to the [PI-LAS workspace](http://127.0.0.1:13000/login) with your administrator account. For a remote installation, [set up SSH port forwarding](deploy/README.md#远程访问) first. See the [deployment guide](deploy/README.md) for service controls, account management, upgrades, and backups.

### Run your first workflow

Start with a LeRobot V3 recording and a Qiniu Kodo bucket. Connect the input directly to the output to check playback and confirm that PI-LAS can save results. This workflow requires no model configuration.

1. **Configure storage.** Upload the recording directory to Kodo, preserving the relative paths under `meta/`, `data/`, and `videos/`. Under **Platform administration → Storage (平台管理 → 存储管理)**, add a readable recording source and enable a separate directory with read and write access for results.
2. **Preview a recording.** In **Datasets → New dataset (数据集 → 新建数据集)**, select the directory that directly contains `meta/info.json`. Create the dataset, open an episode, and switch cameras to check that video and state traces play in sync.
3. **Check the output.** In **Workflows → New workflow (工作流 → 新建工作流)**, select your dataset on the input node (输入数据集). Connect it to the output node (输出数据集) and choose **Run all (运行全部)**. When the run finishes, select **View result dataset (查看结果数据集)** on the output node to check the recording and any existing annotations.

After configuring a video model, add an action timeline node (动作时序标注) between the two nodes to [annotate a batch](docs/guide.en.md#annotate-a-batch), then [review the timeline and export LeRobot files](docs/guide.en.md#review-and-export). For training, [publish a fixed version](docs/training.md) and read it on demand with the [Python SDK](sdk/python/README.md).

<details>
<summary>View the workflow canvas and annotation review screen</summary>

![The workflow canvas connects object recognition, action labeling, and SOP matching](docs/images/workflow-canvas.png)

![Camera footage, joint traces, and action intervals on the same review timeline](docs/images/annotation-review.webp)

</details>

[User guide](docs/guide.en.md) · [Device capture and recording formats](prd/hardware-api.md) · [REST API](prd/developer.md#quickstart)

## Develop from source

Run the Go gateway and Next.js console locally with Git, Go 1.25, Node.js 24, npm, Make, uv, and Docker Compose. Video previews and related tests also require FFmpeg with `libx264`.

### Start the development environment

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
cp -n .env.example .env
chmod 600 .env
```

Edit `.env` in the repository root using [the template](.env.example). Replace `REPLACE_WITH_LOCAL_PASSWORD` in `DATABASE_URL` with your local database password and set `ADMIN_PASSWORD`. You can leave the Kodo and model settings blank for the first launch.

```sh
make env
make run
```

`make env` prepares the development database, runs migrations, and installs missing frontend dependencies. `make run` starts the services in the foreground. Sign in to the [development workspace](http://127.0.0.1:3000/login) with `ADMIN_EMAIL` and `ADMIN_PASSWORD` from `.env`. For subsequent starts, run `make run`.

### Make and verify changes

- **Backend** — Use the [API code guide](api/README.md) to find routes and services. See [workflow nodes](api/service/worknode/README.md) to add operators.
- **Frontend** — Follow [page routes](frontend/src/app) into [feature modules](frontend/src/features). API adapters live in [adapters](frontend/src/adapters).
- **Before committing**, run `make check`. For database changes, point `PILAS_TEST_DATABASE_URL` at a local PostgreSQL instance and run `make test-db`.

[Development guide](docs/development.en.md) · [Live pipeline verification](docs/development.en.md#live-pipeline-verification) · [System design](prd/README.md)

---

[MIT license](LICENSE)

<sub>Demo footage adapted from lsalomme’s <a href="deploy/README.md#公开测试数据">SO-101 recordings</a> under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>. Clips were trimmed, resized, and arranged with measured trajectories and action labels.</sub>
