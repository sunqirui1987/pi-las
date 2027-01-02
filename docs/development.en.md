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

When upgrading, run `make migrate`, restart the gateway, and sign in again. Each browser tab stores its own 12-hour login JWT. Create a new 90-day program JWT in **API Keys**, replace the old key in `PILAS_API_KEY`, update capture and training bindings, and install [SDK 0.6.0](../sdk/python/README.md).

Run `make migrate` on the existing database to apply [declared upgrades](../api/migration/incremental.go) and register new operators. This release preserves data by renaming the retired verification table to `archive_pilas_operator_verifications` in the same schema. Other extra tables are left alone. An archive name conflict or a missing table outside the upgrade plan rolls back the transaction. Review the error and backup before retrying.

Operators, workflows, and subtasks share a PostgreSQL queue. The development configuration starts eight workers per gateway by default. Set `task_queue.concurrency` to a value from 1 to 64 and restart the gateway to change it.

### Platform settings and recordings

Use `make run` for the development gateway and `pi-las start` for an [installed instance](../deploy/README.md#命令行管理). Use `make env` or `pi-las env` to import [the supported fields](development.md#从-env-同步平台配置) from the local `.env`. The local command works before the gateway starts. Both commands verify the administrator without replacing a browser session. Installed instances keep their own database and network settings. Existing connections with matching settings are skipped. Each save is independent. Correct failures and run the command again. The gateway never loads credentials from the shell environment.

With Python 3 and uv, run `make testdata` or `pi-las testdata` to verify the 72 SO-101 recording objects in Qiniu, upload any missing objects, and replay and register the two capture inputs. When uploads are needed, `make testdata` verifies and reuses an extracted `test_data/` directory in the checkout. Move the directory aside and retry if verification fails. Without that directory, the command downloads the 244 MiB release to a temporary file and reports progress every 10 seconds. Rerunning after an interrupted upload reuses verified objects. Run `make demo` or `pi-las demo` to execute the full pipeline.

Run `make cleandata` and type `cleandata` to permanently clear datasets, workflows, operator tasks, training records and their associated indexes and receipts. Press Enter to cancel. The gateway stays online. Accounts, sessions, API keys, platform connections, gateway keys, capture records and Qiniu objects are preserved. Wait for any pending or running jobs to finish first. For an installed instance, see [pi-las cleandata](../deploy/README.md#清理业务数据).

`testdata` reads administrator credentials from `.env` or prompts in the terminal. The importer verifies the administrator. The script signs in separately to register captures. Sealed captures are reused. For a new device upload, the command first looks for a readable API key named after the capture batch or `testdata`, then tries other workspace keys in creation order, oldest first. It creates and revokes a temporary key only if no existing key is readable.

Each run of `demo` or `testdata` obtains its own login JWT and revokes only that login when it exits. On a console `401 UNAUTHENTICATED`, it verifies the original administrator again and retries that request once with the same idempotency key. Device authentication failures, timeouts, and network errors do not trigger a retry.

### Live pipeline verification

Start the development gateway with `make run` on port 3000. Configure Qiniu recording storage, one active result root, the video model, LAS and the Docker ROS 2 runtime. Enable Docker host networking and have the `ros:jazzy-ros-core` image available locally. Run `make testdata` and then `make demo` in another terminal. The default uses uv and Python 3.12. To use an existing environment with the [required packages](../scripts/e2e/requirements.txt), set `E2E_PYTHON=/path/to/python`.

The demo checks the eight cloud datasets and both captures, then submits all eleven workflows to the configured services. It submits the five model workflows in batches of at most two to reduce rate limiting. It checks each published annotation against its run, node, operator, episode, field and output, verifies inputs and completed steps without reuse and compares the four action outputs with the subtask text and boundaries shown in dataset previews. One failure leaves other jobs running but blocks publication.

The SDK reads three new releases covering capture, subtasks and all 32 full episodes. It compares state, actions, axis order, task text and subtasks across the streamed and exported training and validation splits. The command checks language inputs for π0.7 and LingBot, then trains a randomly initialized LeRobot ACT on CPU for one pass over each compatible group in all three exports. It checks parameter updates, independent validation loss, and complete action coverage, including the 11,938 frames in the full recordings. ACT does not use the language input. This check does not evaluate VLA fine-tuning.

Only a complete pass returns zero. Check `data/e2e/<run>/report.jsonl` before restarting. A new run creates new results. The command attempts to revoke temporary keys and remove temporary exports on exit. After an interruption, check for keys ending in `-capture` or `-training`. Retained releases need another key for later access. Use `make test-e2e` for offline tests of the verifier. Neither target runs in regular CI checks.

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
