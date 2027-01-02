# Developing PI-LAS

[Home](../README.en.md) · [简体中文](development.md) · [User guide](guide.en.md)

## Local development

Install [Go 1.25](../go.mod), Node.js 24 (as in CI), npm, Make, and Docker Compose. Video previews and related tests also require FFmpeg with `libx264`.

Make, Docker and CI use mirrors in China for build dependencies. Make sets the Go proxy for its subprocesses. The frontend reads `frontend/.npmrc`. For direct Go commands, set these variables in your shell to use the same mirrors.

```sh
export GOPROXY='https://goproxy.cn|https://mirrors.aliyun.com/goproxy'
export GOSUMDB='sum.golang.org https://goproxy.cn/sumdb/sum.golang.org'
```

For the first setup, run the following command from the repository root. It copies only missing configuration files and preserves existing credentials.

```sh
make config
```

Set the same password in `POSTGRES_PASSWORD` in `postgres.yaml` and in `database_url` in `config.yaml`. Fill in `admin.email`, `admin.name`, and `admin.password` in `config.yaml` to create the first administrator during first deployment. Keep local configuration and state out of version control.

```sh
make pg
make migrate
make ui-install
make run
```

On subsequent starts, ensure PostgreSQL is running and use `make run` or `make ui`. After the first sign-in you can remove the entire `admin` section from the local configuration.

Open the [development console](http://127.0.0.1:3000/login) or [localhost](http://localhost:3000/login) on the same port. Sign in again when switching hosts. `make run` checks required tables and operator IDs without writing to the database. Extra tables do not block startup.

Run `make migrate` on the existing database to apply [declared upgrades](../api/migration/incremental.go) and register new operators. This release preserves data by renaming the retired verification table to `archive_pilas_operator_verifications` in the same schema. Other extra tables are left alone. An archive name conflict or a missing table outside the upgrade plan rolls back the transaction. Review the error and backup before retrying.

Operators, workflows, and subtasks share a PostgreSQL queue. The development configuration starts eight workers per gateway by default. Set `task_queue.concurrency` to a value from 1 to 64 and restart the gateway to change it.

### Sample data and deployment commands

Run `make test_data` at the repository root to download and verify the public samples in `test_data/` using Python 3. This command only downloads files.

After starting the local gateway and configuring recording storage, run `make load-test-data` and sign in at the prompt. It uses `configs/config.yaml`, uploads missing recordings, registers 8 datasets, installs 11 embedded workflows and lists their inputs. Repeated imports reuse matching records. Run the same gateway version as the importer. Confirm external model and LAS calls separately in the console. See the [input and connection requirements](../deploy/README.md#公开测试数据).

On a Linux AMD64 server, `bash install.sh` installs the published Docker images and CLI. Use `pi-las info` to check the deployment directory and login URL, then `pi-las test_data` to upload recordings to that instance’s configured bucket. You can [update the CLI](../deploy/README.md#命令行管理) on an existing instance. The CLI does not control processes started by `make run`.

### Live pipeline verification

Start the development gateway with `make run` on port 3000. Configure Qiniu recording storage, one active result root, the video model, LAS and the Docker ROS 2 runtime. Enable Docker host networking and have the `ros:jazzy-ros-core` image available locally. Run `make verify-e2e` in another interactive terminal. The default uses uv and Python 3.12. To use an existing environment with the [required packages](../scripts/e2e/requirements.txt), set `E2E_PYTHON=/path/to/python`.

Enter `E2E` to permit workspace writes. Authenticate with the sample importer, then sign in as an administrator. The console login replaces that account’s browser session. Signing in again during the run invalidates the verification session. The command imports eight datasets and replays two real recordings over the device API and ROS 2 DDS without moving hardware. After preflight, enter `RUN` to authorize the 11 sample workflows and an additional merge of both recordings. This may incur charges for up to ten video model submissions and four LAS jobs. Cancelling at this point leaves imported data and recordings in place. The gateway receives all eligible sample runs before polling starts. The capture merge (number 0) waits for workflow 9, which shares its definition. One failure leaves the other jobs running but blocks publication.

The SDK reads three new releases covering capture, subtasks and all 32 full episodes. The command checks language inputs for π0.7 and LingBot, then validates one CPU optimizer step and held-out loss with randomly initialized LeRobot ACT on each of the capture and subtask exports. ACT does not use the language input. This check does not evaluate VLA fine-tuning.

Only a complete pass returns zero. Check `data/e2e/<run>/report.jsonl` before restarting. A new run creates new records and may incur new charges. The command attempts to revoke its temporary key and remove temporary exports on exit. If interrupted, check for a leftover key named after the run directory with the suffix `-capture` or `-training`. Retained releases need another key for later access. Use `make test-e2e` for offline tests of the verifier. Neither target runs in regular CI checks.

### Adding operators and workflow nodes

Register an operator in [operator/builtin/tasks.go](../api/service/operator/builtin/tasks.go) and run `make migrate` to make its single-step node available. Connect operators on the canvas and select the upstream output for each input. See the [operator and workflow guide](../api/service/worknode/README.md).

## Tests and coverage

Run these commands from the repository root. All except `make check` require `PILAS_TEST_DATABASE_URL` pointing to local PostgreSQL. You can reuse the development database. Tests create and remove isolated schemas. Coverage fails if the connection is missing.

| Command         | Scope                                                                                            |
| --------------- | ------------------------------------------------------------------------------------------------ |
| `make verify-workflows-mock` | Run [eight workflow fixtures](../api/router/testdata/workflows/) and check file round trips with simulated cloud services |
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

CI checks that both reports include source paths and execution counts. Coverage percentages are informational.

[GitHub Actions](../.github/workflows/docker.yml) retains the Go profile and LCOV for 14 days and uploads them to [Codecov](https://app.codecov.io/gh/sunqirui1987/pi-las) using [OIDC](https://github.com/codecov/codecov-action#using-oidc). [Codecov settings](../codecov.yml) track overall, backend, and frontend coverage. The 80% target for changed lines is informational and does not gate releases. Pushes to `main` or version tags publish [GHCR images](../deploy/README.md) after verification and container tests pass.

CI starts the console and its dependencies in an isolated Compose project, waits for service health checks, then removes the project and its temporary volumes.

## Documentation

The detailed guides are in Simplified Chinese.

- **Product** · [Features](../prd/product-prd.md) · [Interaction design](../prd/ued-prd.md)
- **Operators** · [Operator design](engineering/operators.md) · [Client API](../prd/developer.md) · [Workflow nodes](../api/service/worknode/README.md)
- **Engineering** · [Code guide](../api/README.md) · [Architecture](../prd/technical-prd.md) · [Deployment](../deploy/README.md) · [Logging](../prd/backend-logging.md) · [Contributing guidelines](../AGENTS.md)
