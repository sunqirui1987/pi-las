<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<p align="center">
  <strong>Open-source annotation workspace for robotics</strong><br>
  Generate action timelines from multi-camera recordings, review each segment, and export LeRobot V3 datasets.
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
  <a href="#running-a-workflow">Workflows</a> ·
  <a href="prd/developer.md#quickstart">API</a> ·
  <a href="README.md">简体中文</a>
</p>

[![Annotation review showing the source video, color-coded action segments, timestamps, and descriptions](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

Each annotated episode has an action timeline. Select a segment to check its **action label, start and end times, and description** against the original video.

## Why PI-LAS

Preparing multi-camera recordings for robot training involves finding action boundaries, reviewing labels, and matching every annotation to its source episode. PI-LAS keeps these steps in one workspace.

- **Draft annotations in batches.** Connect object recognition, action labeling, and procedure matching on the canvas. A video model processes each episode, and your team can reuse the workflow on the next batch.
- **Review against the video.** Jump to an action on the timeline, switch camera views, and adjust the interval or description. Save edits as a new dataset while keeping the original recordings and previous labels.
- **Use the results in training scripts.** LeRobot V3 exports keep annotations aligned with their source episodes. Read annotations line by line from JSONL or load each episode’s action intervals from Parquet.

## Quick start

Sign in and browse [operator examples](#operators) without cloud credentials. Choose [Docker Compose](#self-host-with-docker-compose) to try the workspace or [run from source](#run-from-source) to work on the Go backend or Next.js frontend. Docker deployments and local development use separate databases and accounts by default.

### Self-host with Docker Compose

#### Install with one command

On Linux AMD64, install Docker, Docker Compose v2.30+, Bash, and wget. If you have the repository, run [`install.sh`](install.sh) from its root.

```sh
bash install.sh
```

Alternatively, download the installer directly from the repository. No checkout or GitHub Release is required.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

The installer creates `./pi-las/`, writes `docker-compose.yml` and its supporting files, then pulls the [API](https://github.com/sunqirui1987/pi-las/pkgs/container/pi-las-api) and [web](https://github.com/sunqirui1987/pi-las/pkgs/container/pi-las-web) images from the same commit in the most recent successful Docker release on `main`. Once the services are healthy, create an administrator at the prompt and sign in at [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login). For remote servers, use [SSH forwarding or an HTTPS proxy](deploy/README.md#远程访问).

Run `pi-las` on the server for a numbered management menu, or use the commands directly.

```sh
pi-las info
pi-las doctor
pi-las config
pi-las admin
pi-las backup
pi-las upgrade
```

Option 8 lets the server operator reset the administrator email and password without the old password. This ends the previous session. Both `pi-las reinstall` and `pi-las uninstall` preserve data volumes.

Each upgrade checks the latest published build. It pulls images before briefly stopping the application for backup and migration. Newer source builds are never downgraded. [Add the command to an existing installation](deploy/README.md#命令行管理).

**To generate files and start the services yourself**, use the commands below instead. Both modes preserve existing `pi-las/` directories.

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash -s -- --install-only
```

When you are ready to start, run these commands. The last one creates the first administrator.

```sh
cd pi-las
docker compose up -d --wait
docker compose run --rm admin
```

Locally, use `bash install.sh --install-only`. In this mode run `./bin/pi-las` inside the instance directory. [Choose a version, verify the script, and upgrade](deploy/README.md#版本安装).

#### Build images locally

To run the current source, build and start the images from the **repository root**. Docker supplies Go, Node.js, and PostgreSQL.

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
docker compose up -d --build
```

#### First login and common commands

Open your deployment directory (`cd pi-las` after script installation). If you have not yet created or [preconfigured an administrator](deploy/README.md#首次部署与再次启动), run the following command.

```sh
docker compose run --rm admin
```

Enter an email and a password (at least 12 characters, at most 72 bytes), then sign in at [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login). Run subsequent commands from the same directory.

| Task                       | Command                                                           |
| -------------------------- | ----------------------------------------------------------------- |
| Check service status       | `docker compose ps -a`                                            |
| Investigate startup errors | `docker compose logs --tail=100 prepare postgres migrate api web` |
| Stop and keep data         | `docker compose down`                                             |
| Start again                | `docker compose up -d`                                            |

`prepare` and `migrate` should show `Exited (0)` after setup. **Do not add `-v` to `down`**. It removes the volumes holding the database and keys. See the [deployment guide](deploy/README.md) for custom ports, prebuilt images, and backups.

### Run from source

Install Go 1.25, Node.js 24, npm, Make, and Docker Compose. Docker runs the development database while the backend and frontend run on your machine. Video previews and clipping also require FFmpeg with `libx264`.

**1. Get the source and create local configuration files.** If you already have a checkout, run just `make config` from its root. This leaves existing files in place.

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
make config
```

**2. Edit the two generated files.** Keep these local copies and your passwords out of version control.

| Local file              | First-time settings                                                                                                                                                |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `configs/postgres.yaml` | Replace the `POSTGRES_PASSWORD` placeholder with a database password.                                                                                              |
| `configs/config.yaml`   | Replace `REPLACE_WITH_LOCAL_PASSWORD` in `database_url` with the same password. Set `admin.email`, `admin.name`, and `admin.password` for the first administrator. |

Use random letters and digits for the database password to avoid URL escaping. Choose a separate administrator password of at least 12 characters and at most 72 bytes.

**3. Start the development environment.**

```sh
make pg          # Start PostgreSQL on port 54110
make migrate     # Initialize the database, register operators, and create the administrator
make ui-install  # Install frontend dependencies
make run         # Start the Go gateway and Next.js console together
```

Sign in at [http://127.0.0.1:3000/login](http://127.0.0.1:3000/login) with the administrator email and password you configured. The Go gateway listens on `127.0.0.1:8080` by default. After signing in, you can remove the entire `admin` section from the local configuration.

Press `Ctrl+C` to stop both application processes. PostgreSQL keeps running. For subsequent starts, check that the database is running and use `make run`. Run `make migrate` first if the schema or operator list has changed. See the [development and testing guide](docs/development.en.md).

### Deploy on Qiniu

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="Open Qiniu in a new tab · On GitHub, hold ⌘ or Ctrl while clicking"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="Deploy on Qiniu"></a>

You can also deploy directly on Qiniu without cloning the repository. If no administrator was configured, copy the one-time code from the sandbox file manager and [create the administrator in your browser](deploy/qiniu/README.md#first-login).

## Running a workflow

[![PI-LAS workflow connecting an input dataset to object recognition, action labeling, SOP matching, and an output dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

1. **Start with a small batch.** As administrator, configure a Qiniu Kodo recording source in storage settings (存储管理). In Datasets (数据集), register the LeRobot V3 directory that directly contains `meta/info.json` and [preview an episode](docs/guide.en.md#register-a-dataset-and-preview-recordings).
2. **Check the input.** Create a workflow, connect the input dataset directly to the output dataset, select the registered dataset, and choose Run all (运行全部). Open the new dataset from the output node. You should see the original recordings and existing labels. This step calls no model and adds no annotations.
3. **Label the batch.** Have the administrator configure a [video-capable model](prd/developer.md#三个视频标注算子). Insert Object recognition → Action timeline between the input and output. Choose a camera, pass the object list to the action node, and run the workflow again. To [match actions to a list of instructions](docs/guide.en.md#annotate-a-batch), add the SOP timeline node.
4. **Review and export.** Check action boundaries against the video, make corrections, and choose Save as new dataset (保存为新数据集). Once the administrator configures a separate output location, [export to Kodo](docs/guide.en.md#review-and-export). Use `_SUCCESS.json` to verify the exported files.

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
