<h1 align="center">
  <img src="docs/images/pi-las.svg" width="252" alt="PI-LAS">
</h1>

<h3 align="center">A self-hosted workspace for robot learning data</h3>

<p align="center"><strong>Identify objects, label actions, and find when each step happens in a recording.</strong></p>

<p align="center">
  Build visual workflows to annotate LeRobot V3 recordings in batches.<br>
  Review labels against the video, export a new dataset, or call individual operators through the API.
</p>

<p align="center">
  <a href="#docker-installation"><img src="https://img.shields.io/badge/Self--hosted-Yes-0891b2" alt="Self-hosted: Yes"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="License: MIT"></a>
  <a href="prd/developer.md#三个视频标注算子"><img src="https://img.shields.io/badge/Models-OpenAI%20compatible-6842ad" alt="Models: OpenAI compatible"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.25-0891b2?logo=go&amp;logoColor=white" alt="Go 1.25"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Deploy-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Deploy: Docker Compose"></a>
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://img.shields.io/github/actions/workflow/status/sunqirui1987/pi-las/docker.yml?branch=main&amp;label=Code%20Quality&amp;logo=github&amp;logoColor=white" alt="Code Quality"></a>
  <a href="#verification"><img src="https://img.shields.io/badge/codecov-not%20configured-737b86?logo=codecov" alt="codecov: not configured"></a>
</p>

<p align="center"><strong>English</strong> · <a href="README.md">简体中文</a></p>

<p align="center">
  <a href="#docker-installation">Docker</a> ·
  <a href="#operators">Operators</a> ·
  <a href="#running-a-workflow">Workflows</a> ·
  <a href="prd/developer.md">API</a> ·
  <a href="#local-development">Development</a> ·
  <a href="#documentation">Docs</a>
</p>

<p align="center">
  <a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" alt="Deploy on Qiniu" height="36"></a><br>
  <a href="deploy/qiniu/README.md#first-login">Metered Qiniu LAS deployment · First login and data retention</a>
</p>

[![A completed workflow passes a recording through object recognition, action labeling, and SOP matching before publishing a dataset](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

**When did one gripper pass the green bottle to the other?** In this tabletop cleanup example, the first operator identifies the bottle. The next marks the pick and handoff intervals. The last matches those intervals to candidate steps in a standard operating procedure (SOP). Open the resulting dataset to check the timing against the video.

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

## Operators

Open **在线测试** on an operator card to try a sample or edit the input. Each test runs a real task. The console asks for confirmation before sending data to an external service, which may incur charges.

[![The operator catalog lists four video understanding operators and three LAS operators, with API guides and online tests](docs/images/operators.png)](docs/images/operators.png)

The administrator configures connections under **平台管理**. All members can run registered operators.

| Task                                                  | Operators                                                   | Connection                                                                                                                      |
| ----------------------------------------------------- | ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Label interactions and find SOP steps                 | Object recognition, action timeline, candidate SOP timeline | An [OpenAI-compatible Chat Completions endpoint](prd/developer.md#三个视频标注算子) with video input                            |
| Review label structure and compare actions with video | Annotation quality check                                    | [Local checks and a Seed model](prd/developer.md#annotation-quality) through the model connection                               |
| Check recordings or process video                     | Data precheck, privacy masking, depth estimation            | A [Volcengine LAS](prd/developer.md#las) key for Beijing (`LAS_DEFAULT_API_KEY`), plus an Ark API key for custom precheck rules |

**API access.** Use a service token issued by the administrator. Send the operator ID and input to `POST /v1/operators/submit` with an `Idempotency-Key` header. Use the same token, operator ID, and returned task ID to query `POST /v1/operators/poll`. Try the [video precheck example](prd/developer.md#quickstart).

## Running a workflow

Members share datasets and can edit or run each other’s workflows. Each card shows the status of your latest run. Open **任务中心** to see your own task receipts.

[![The workflow list shows node previews, node counts, and the latest run status beside the new workflow button](docs/images/workflows.png)](docs/images/workflows.png)

### From recordings to labels

1. **Connect a recording.** Ask the administrator to configure a Qiniu source under **存储管理**. In **数据集**, select a [LeRobot V3 root directory](prd/product-prd.md#数据集), confirm the index, and preview the camera views.
2. **Connect the nodes.** Follow the example above from input dataset through object recognition, action timeline, and SOP matching to output dataset. Choose the camera for each video node. Use **补充提示来源** to pass results from the same episode to the next node. Enter one candidate step per line.
3. **Run the workflow.** Choose how many episodes to process concurrently on the input node and select **运行全部**. Each clip triggers a separate model call and may incur charges. Follow progress on the canvas or open the run details to inspect individual episodes and clips.

After a confirmed failure, **继续未完成步骤** resumes the run and reuses successful results. For `MODEL_RESULT_UNKNOWN`, check the original request with the provider before starting a new run to avoid duplicate charges.

### Review and export

Once all steps succeed, open the shared dataset from the output node. Check for gaps or empty results, adjust action boundaries, and edit labels against the original video. Choose **保存为新数据集** to preserve the original and use the reviewed version in another workflow.

To export, the administrator must configure a separate output directory with read and write access and an official Qiniu HTTPS S3 regional endpoint. Select **导出到七牛云** on the desired version and wait for verification before using the returned directory. Repeating the export checks and reuses identical files. See [dataset delivery](api/service/dataset/README.md).

## Local development

Install [Go 1.25](go.mod), Node.js 20.9+, npm, Make, and Docker Compose. Video previews and related tests also require FFmpeg with `libx264`.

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

### Verification

| Command        | Scope                                                                                                    |
| -------------- | -------------------------------------------------------------------------------------------------------- |
| `make check`   | Go formatting, static analysis and tests, frontend formatting, tests, type checking and production build |
| `make test-db` | Gateway, routing, migration and recovery tests against PostgreSQL                                        |
| `make verify`  | Full checks including the frontend and all Go tests with race detection and simulated models             |

The last two commands require `PILAS_TEST_DATABASE_URL` pointing to local PostgreSQL. You can reuse the database started by `make pg`. Tests create and clean up temporary schemas and fail if the connection setting is missing.

[GitHub Actions](.github/workflows/docker.yml) runs `make verify` and container tests. Pushes to `main` and release tags publish verified images to GHCR. The workflow does not currently upload coverage reports to Codecov.

## Documentation

The detailed guides are in Simplified Chinese.

- **Product** · [Features](prd/product-prd.md) · [Interaction design](prd/ued-prd.md)
- **Operators** · [Operator design](prd/operator-design.md) · [Client API](prd/developer.md) · [Workflow nodes](api/service/worknode/README.md)
- **Engineering** · [Architecture](prd/technical-prd.md) · [Deployment](deploy/README.md) · [Logging](prd/backend-logging.md) · [Contributing guidelines](AGENTS.md)

## License

[MIT License](LICENSE) © 2026 PI-LAS contributors
