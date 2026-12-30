# Developing PI-LAS

[Home](../README.en.md) · [简体中文](development.md) · [User guide](guide.en.md)

## Local development

Install [Go 1.25](../go.mod), Node.js 24 (as in CI), npm, Make, and Docker Compose. Video previews and related tests also require FFmpeg with `libx264`.

Make, Docker, CI and Qiniu builds use mirrors in China. Make sets the Go proxy for its subprocesses. The frontend reads `frontend/.npmrc`. For direct Go commands, set these variables in your shell to use the same mirrors.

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

Run `make migrate` on the existing database to apply [declared upgrades](../prd/technical-prd.md#工作台初始化) and register new operators. This release preserves data by renaming the retired verification table to `archive_pilas_operator_verifications` in the same schema. Other extra tables are left alone. An archive name conflict or a missing table outside the upgrade plan rolls back the transaction. Review the error and backup before retrying.

Operators, workflows, and subtasks share a PostgreSQL queue. The development configuration starts eight workers per gateway by default. Set `task_queue.concurrency` to a value from 1 to 64 and restart the gateway to change it.

### Adding operators and workflow nodes

Register an operator in [operator/builtin/tasks.go](../api/service/operator/builtin/tasks.go) and run `make migrate` to make its single-step node available. Define reusable multi-step nodes in Go under [worknode/builtin](../api/service/worknode/builtin). See the [operator and workflow guide](../api/service/worknode/README.md).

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

[GitHub Actions](../.github/workflows/docker.yml) retains the Go profile and LCOV for 14 days and uploads them to [Codecov](https://app.codecov.io/gh/sunqirui1987/pi-las) using [OIDC](https://github.com/codecov/codecov-action#using-oidc). [Codecov settings](../codecov.yml) track overall, backend, and frontend coverage. The 80% target for changed lines is informational and does not gate releases. Pushes to `main` or version tags publish [GHCR images](../deploy/README.md) after verification and container tests pass.

### Container checks

Run these commands from the repository root. The script uses a separate Compose project and temporary volumes to check initialization retries, same-origin login, permissions, video encoding, gateway recreation, and backup restoration. It removes its project on exit and requires no cloud credentials.

```sh
docker compose build api web
python3 -m scripts.verify_compose
```

## Documentation

The detailed guides are in Simplified Chinese.

- **Product** · [Features](../prd/product-prd.md) · [Interaction design](../prd/ued-prd.md)
- **Operators** · [Operator design](../prd/operator-design.md) · [Client API](../prd/developer.md) · [Workflow nodes](../api/service/worknode/README.md)
- **Engineering** · [Code guide](../api/README.md) · [Architecture](../prd/technical-prd.md) · [Deployment](../deploy/README.md) · [Logging](../prd/backend-logging.md) · [Contributing guidelines](../AGENTS.md)
