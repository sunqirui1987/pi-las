<h1 align="center">
  <img src="docs/images/pi-las.svg" width="252" alt="PI-LAS">
</h1>

<h3 align="center">An open-source data processing workspace for embodied AI</h3>

<p align="center">
  <strong>Turn robot demonstrations into LeRobot datasets with action timelines you can review.</strong><br>
  Connect multi-camera recordings, label objects and actions in batches, match procedure steps, and export a reviewed version.
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong></p>

<p align="center">
  <a href="#example-annotations">Examples</a> ·
  <a href="#docker-installation">Deploy</a> ·
  <a href="#running-a-workflow">First workflow</a> ·
  <a href="#operators">Seven operators</a> ·
  <a href="#api">API</a> ·
  <a href="#tests-and-coverage">Test coverage</a>
</p>

<p align="center">
  <a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" alt="Deploy on Qiniu" height="36"></a><br>
  <a href="deploy/qiniu/README.md#first-login">Metered Qiniu LAS deployment · First login and data retention</a>
</p>

[![PI-LAS canvas connecting the input dataset to object recognition, action labeling, SOP matching, and the output dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

## Example annotations

**Which gripper picked up the green bottle, and when?** Jump to 16 seconds in the [dual-arm cleanup video](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4) and compare it with the two example outputs below. The descriptions are translated from the linked JSON.

| Video time | [Action timeline](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) | [Matched standard operating procedure (SOP) step](api/service/operator/embodiedcaption/soptimeline/examples/output.json) |
| ---------- | ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| 2–6 s      | `Move` · The gripper on the right moves a light-colored cylindrical bin.                    | Reposition the bin on the table.                                                                                         |
| 16–18 s    | `Pick` · The gripper on the left lifts a green plastic bottle off the table.                | Pick up the green plastic bottle.                                                                                        |

**Annotators** can jump to an action, compare camera views, and refine its boundaries. **Data engineers** can run the same workflow across episodes and retain each step’s output. **Robotics researchers** can read action segments from Parquet or use individual operators in an existing pipeline.

For a quality check, compare the [circuit board recording](frontend/public/operators/embodied_annotation_quality_check/before.mp4) with its [review report](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json). Four of five segments pass. The third (7.70–21.93 s) contains several stages and needs to be split at the action boundaries. You can inspect these examples without a deployment or a model call.

Run this local query with `jq` from the repository root to list flagged segments, their start and end times in seconds, and the issue type.

```sh
jq -r '.result.segment_results[] | select(.verdict != "PASS") |
  [.segment_id, .start, .end, .issues[].issue_type] | @tsv' \
  api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json
# board-03    7.7    21.933333    missing_split
```

## Docker installation

To deploy from source, install Docker Compose v2 and Python 3.9+. Start in the repository root and replace the example email with the administrator’s address.

```sh
cd deploy
python3 init.py --email admin@example.com --port 13000
docker compose -f compose.yaml -f compose.build.yaml build api web
docker compose up -d --wait postgres
docker compose run --rm migrate
docker compose up -d --wait api web
```

Sign in to the [console](http://127.0.0.1:13000/login) with that address and the initial password in `deploy/private/config.yaml`. Store the password securely and remove the entire `admin` section. Back up `deploy/private/` and `deploy/.env` alongside the database.

See the [deployment guide](deploy/README.md) for prebuilt images, HTTPS, upgrades, and recovery.

## Running a workflow

### Try two episodes without a model

This walkthrough requires a Qiniu Kodo recording source. You can skip the model and Volcengine LAS setup. To try a single public video instead, see [Operators](#operators).

1. Upload the entire [sample dataset](api/router/testdata/embodied-caption-demo) to an authorized Kodo bucket. Preserve the relative paths under `meta/`, `data/`, and `videos/`. The sample has two simulated robot arm episodes with 144 frames in total at 12 FPS.
2. As administrator, configure the source in storage settings (存储管理). In Datasets (数据集), register the directory that directly contains `meta/info.json`. Check that you can preview the front camera in both episodes.
3. Create a workflow, select the dataset, and connect the input directly to the output. Choose Run all (运行全部). Open the new dataset from the output node and verify both episodes. A direct connection validates recordings and preserves existing annotations without generating new ones.

### Annotate a batch

Choose recordings that show the task. Follow the canvas above to connect **Input dataset → Object recognition → Action timeline → SOP timeline → Output dataset**.

1. **Select the video.** Have the administrator configure a [video-capable model](prd/developer.md#三个视频标注算子). Choose the camera on each node and set the view for object recognition.
2. **Pass context between steps.** In the action node, use the supplemental prompt source (补充提示来源) to select the object list for the same episode. Bind the action output to the SOP node and enter the [candidate steps](api/service/operator/embodiedcaption/soptimeline/examples/input.json), one per line. No matches produce an empty list.
3. **Start small.** Each node processes 1–4 episodes concurrently. The workflow splits these three video tasks into windows of up to eight seconds. Each window can incur a separate model charge. Object IDs are local to a window.
4. **Check the result.** The shared dataset is published when every step succeeds. For a confirmed failure, locate the episode and window, then resume unfinished steps (继续未完成步骤) to reuse confirmed results. If you see `MODEL_RESULT_UNKNOWN`, check with the provider before starting a new run to avoid duplicate charges.

[![Shared workflows with node connections and the current member’s latest run status](docs/images/workflows.png)](docs/images/workflows.png)

### Review and export

Inspect action segments, gaps, and empty outputs against the original video. Edit boundaries or labels and choose Save as new dataset (保存为新数据集). The recording and previous result remain available. You can use the reviewed version as input to another workflow.

The administrator configures a separate Kodo output directory, an official Qiniu regional HTTPS S3 endpoint, and read/write access. Choose Export to Qiniu (导出到七牛云) and open the returned directory.

| File                         | What to read                                                                                                               |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `_SUCCESS.json`              | Check file paths, sizes, and SHA-256 digests before downstream processing.                                                 |
| `meta/annotations.jsonl`     | Read annotations line by line for sampling or custom scripts.                                                              |
| `meta/episodes/**/*.parquet` | Decode `pi_las/action_segments` and `pi_las/annotations`. Timestamps are in seconds relative to the start of each episode. |

Repeat exports verify and reuse identical files. See [export examples and run limits](api/service/dataset/README.md#使用导出文件).

## Operators

Each operator runs independently. Follow the links for sample JSON or open Online test (在线测试) in the console to edit a prefilled input. **Running a test submits a real job.** The console asks for confirmation before each external call, which may incur charges.

| Operator                                                                                                                | Question                                             | Output                                              |
| ----------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | --------------------------------------------------- |
| [Recording precheck](api/service/operator/las/precheck/examples/output.json)                                            | Where does the video go black or show other defects? | Checks, verdicts, and affected intervals            |
| [Object recognition](api/service/operator/embodiedcaption/objectrecognition/examples/output.json)                       | Which arm interacts with which object?               | Instances, arm, timestamps, and visual evidence     |
| [Action timeline](api/service/operator/embodiedcaption/actiontimeline/examples/output.json)                             | When does each grasp or transfer start and end?      | Task description, skill labels, and intervals       |
| [SOP timeline](api/service/operator/embodiedcaption/soptimeline/examples/output.json)                                   | Which of the supplied steps occurred?                | Exact candidate text and matched intervals          |
| [Annotation quality check](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | Which segments need splitting or human review?       | Per-segment verdicts, evidence, and suggested edits |
| [Privacy masking](api/service/operator/las/privacy/examples/output.json)                                                | How can I blur cards, screens, or license plates?    | Detection JSON and an optional masked MP4           |
| [Depth estimation](api/service/operator/las/depth/examples/output.json)                                                 | How can I extract depth from mono or stereo video?   | Frame count, frame rate, and artifact manifest      |

[![Catalog of seven operators with sample media, online tests, and API instructions](docs/images/operators.png)](docs/images/operators.png)

### Data and external services

You can self-host the console, Go gateway, task queue, and PostgreSQL. Members share datasets and workflows. Each member sees their own task receipts. The administrator manages connections and service tokens. Confirm the selected provider may receive the relevant video or URL before running a job.

- **Object, action, and SOP labeling** use an [OpenAI-compatible Chat Completions endpoint](prd/developer.md#三个视频标注算子) that supports video input.
- **Annotation quality checks** combine local rules with video review by [Seed 2.1 Pro](prd/developer.md#annotation-quality).
- **Precheck, masking, and depth estimation** require a [Volcengine LAS Beijing](prd/developer.md#las) connection with `LAS_DEFAULT_API_KEY`. Custom prechecks also require an Ark API key. Masking accepts a readable Kodo URL and **requires an authorized Volcengine TOS output directory**. Copy the results separately to store them in Kodo. See [masking and storage](prd/developer.md#隐私信息打码).

## API

Try the [runnable Submit and Poll example](prd/developer.md#quickstart) with a ten-second black-screen video. Use an administrator-issued PI-LAS service token in `Authorization: Bearer <token>`. The gateway supplies provider credentials.

| Request                     | Send                                                           | Response                                                                         |
| --------------------------- | -------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `POST /v1/operators/submit` | `Idempotency-Key` header, `operator_id` and `data` in the body | HTTP 202 acknowledges acceptance. Save `metadata.task_id`.                       |
| `POST /v1/operators/poll`   | Original token, `operator_id`, and `task_id`                   | Poll every few seconds while `PENDING` or `RUNNING`. Read `data` on `COMPLETED`. |

If you lose the submission response, retry with the same key and body within 24 hours. A different body with the same key returns HTTP 409. In the [sample result](api/service/operator/las/precheck/examples/output.json), `blackScreen` flags the full 0–10 s interval.

## Local development

Install [Go 1.25](go.mod), Node.js 24 (as in CI), npm, Make, and Docker Compose. Video previews and related tests also require FFmpeg with `libx264`.

From the repository root, copy the sample configuration files.

```sh
cp -n configs/config.example.yaml configs/config.yaml
cp -n configs/postgres.example.yaml configs/postgres.yaml
chmod 600 configs/config.yaml configs/postgres.yaml
```

Set the same password in `POSTGRES_PASSWORD` in `postgres.yaml` and in `database_url` in `config.yaml`. Fill in `admin.email`, `admin.name`, and `admin.password` in `config.yaml` to create the first administrator during migration. Keep local configuration and state out of version control.

```sh
make pg
make migrate
make ui-install
make run
```

Open the [development console](http://127.0.0.1:3000/login). `make migrate` initializes an empty workspace and registers the bundled operators. `make run` checks the schema and operator IDs without modifying them, then starts the gateway and console. For an incompatible schema, preserve the existing database and use a new empty PostgreSQL schema. See [workspace initialization](prd/technical-prd.md#工作台初始化).

Operators, workflows, and subtasks share a PostgreSQL queue. The development configuration starts eight workers per gateway by default. Set `task_queue.concurrency` to a value from 1 to 64 and restart the gateway to change it.

### Adding operators and workflow nodes

Register an operator in [operator/builtin/tasks.go](api/service/operator/builtin/tasks.go) and run `make migrate` to make its single-step node available. Define reusable multi-step nodes in Go under [worknode/builtin](api/service/worknode/builtin). See the [operator and workflow guide](api/service/worknode/README.md).

## Tests and coverage

Run these commands from the repository root. All except `make check` require `PILAS_TEST_DATABASE_URL` pointing to local PostgreSQL. You can reuse the development database. Tests create and remove isolated schemas. Coverage fails if the connection is missing.

| Command         | Scope                                                                                            |
| --------------- | ------------------------------------------------------------------------------------------------ |
| `make check`    | Go formatting, vet, and tests plus frontend formatting, tests, production build, and type checks |
| `make test-db`  | PostgreSQL integration tests for the gateway, routing, migrations, and recovery                  |
| `make coverage` | Cross-package Go statement coverage with race detection and frontend TS/TSX line coverage        |
| `make verify`   | CI checks including static analysis, production build, and both coverage reports                 |

```sh
# Replace the placeholder with your local development database password.
export PILAS_TEST_DATABASE_URL='postgres://pilas:REPLACE_WITH_LOCAL_PASSWORD@127.0.0.1:54110/pilas?sslmode=disable'
make coverage
```

Open `coverage/go.html` and `coverage/frontend/lcov-report/index.html` in a browser. Go counts application code reached across package boundaries. Frontend totals include source files that tests never load. The two reports measure different units.

**CI requires Go statement coverage above 85% and frontend line coverage above 80%.** If either check fails, `make verify` blocks publication.

[GitHub Actions](.github/workflows/docker.yml) retains the Go profile and LCOV for 14 days and uploads them to [Codecov](https://app.codecov.io/gh/sunqirui1987/pi-las) using [OIDC](https://github.com/codecov/codecov-action#using-oidc). The badge gets its baseline after the first successful upload from `main`. [Codecov settings](codecov.yml) track overall, backend, and frontend coverage. The 80% target for changed lines is informational and does not gate releases. Pushes to `main` or version tags publish [GHCR images](deploy/README.md) after verification and container tests pass.

## Documentation

The detailed guides are in Simplified Chinese.

- **Product** · [Features](prd/product-prd.md) · [Interaction design](prd/ued-prd.md)
- **Operators** · [Operator design](prd/operator-design.md) · [Client API](prd/developer.md) · [Workflow nodes](api/service/worknode/README.md)
- **Engineering** · [Code guide](api/README.md) · [Architecture](prd/technical-prd.md) · [Deployment](deploy/README.md) · [Logging](prd/backend-logging.md) · [Contributing guidelines](AGENTS.md)

## License

[MIT License](LICENSE) © 2026 PI-LAS contributors
