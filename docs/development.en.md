# Developing PI-LAS

[Home](../README.en.md) · [简体中文](development.md) · [User guide](guide.en.md)

## Local development

Install [Go 1.25](../go.mod), Node.js 24 (as in CI), npm, Make, and Docker Compose. Video previews and related tests also require FFmpeg with `libx264`.

Make, Docker and CI use mirrors in China for build dependencies. Make sets the Go proxy for its subprocesses. The frontend reads `frontend/.npmrc`. For direct Go commands, set these variables in your shell to use the same mirrors.

```sh
export GOPROXY='https://goproxy.cn|https://mirrors.aliyun.com/goproxy'
export GOSUMDB='sum.golang.org https://goproxy.cn/sumdb/sum.golang.org'
```

Install uv and fill out `.env` at the repository root using [the example](../.env.example). If the file is absent, the first invocation creates a private template and stops for the database and administrator passwords.

```sh
make env
make run
```

`make env` writes private YAML files, retains ROS and queue settings, starts the development database if the local port refuses connections, runs migrations and installs missing Next.js dependencies. It creates the first administrator only on initial setup and verifies the supplied administrator before synchronizing platform settings. It never changes existing passwords. Restart the gateway after changing startup settings.

Open the [development console](http://127.0.0.1:3000/login) or [localhost](http://localhost:3000/login) on the same port. Sign in again when switching hosts. `make run` checks required tables and operator IDs without writing to the database. Extra tables do not block startup.

Run `make migrate` on the existing database to apply [declared upgrades](../api/migration/incremental.go) and register new operators. This release preserves data by renaming the retired verification table to `archive_pilas_operator_verifications` in the same schema. Other extra tables are left alone. An archive name conflict or a missing table outside the upgrade plan rolls back the transaction. Review the error and backup before retrying.

Operators, workflows, and subtasks share a PostgreSQL queue. The development configuration starts eight workers per gateway by default. Set `task_queue.concurrency` to a value from 1 to 64 and restart the gateway to change it.

### Platform settings and recordings

Use `make run` for the development gateway and `pi-las start` for an [installed instance](../deploy/README.md#命令行管理). Use `make env` or `pi-las env` to import [the supported fields](development.md#从-env-同步平台配置) from the local `.env`. The local command works before the gateway starts. Both commands verify the administrator without replacing a browser session. Installed instances keep their own database and network settings. Existing connections with matching settings are skipped. Each save is independent. Correct failures and run the command again. The gateway never loads credentials from the shell environment.

With Python 3 and uv, run `make testdata` or `pi-las testdata` to download and verify all SO-101 recordings, decode both cameras, and build `data/testdata/index.json`. The four clips overlap the 32 full episodes. This step does not upload any data. Run `make demo` or `pi-las demo` to verify those same files and execute the full pipeline.

### Live pipeline verification

Start the development gateway with `make run` on port 3000. Configure Qiniu recording storage, one active result root, the video model, LAS and the Docker ROS 2 runtime. Enable Docker host networking and have the `ros:jazzy-ros-core` image available locally. Run `make demo` in another interactive terminal. The default uses uv and Python 3.12. To use an existing environment with the [required packages](../scripts/e2e/requirements.txt), set `E2E_PYTHON=/path/to/python`.

Authenticate with the sample importer, then sign in as an administrator. The console login replaces that account’s browser session. Signing in again during the run invalidates the verification session. The command imports eight datasets and replays two real recordings over the device API and ROS 2 DDS without moving hardware. It reports the expected submission counts after preflight and submits eligible sample workflows before polling. The run may incur charges for up to ten video model submissions and four LAS jobs. The capture merge (number 0) waits for workflow 9, which shares its definition. One failure leaves the other jobs running but blocks publication.

The SDK reads three new releases covering capture, subtasks and all 32 full episodes. The command checks language inputs for π0.7 and LingBot, then trains a randomly initialized LeRobot ACT on CPU for one pass over each compatible group in all three exports. It checks parameter updates, independent validation loss, and complete action coverage, including the 11,938 frames in the full recordings. ACT does not use the language input. This check does not evaluate VLA fine-tuning.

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
