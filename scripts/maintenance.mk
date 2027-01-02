# 工程检查、持续集成、显式数据库维护和打包。由根 Makefile 引入。
.PHONY: test check verify check-go-static check-ui test-ui coverage coverage-go coverage-ui
.PHONY: require-test-db test-db
.PHONY: pg migrate ui-install
.PHONY: verify-workflows-mock ros-publisher training-sdk test-training-sdk test-e2e

test:
	go test ./...

# 日常检查不生成覆盖率报告，提供本地 PostgreSQL 连接时也执行数据库用例。
check: check-go-static test check-ui

# CI 每端执行一次覆盖率测试，同时检查前端生产构建。
verify: require-test-db check-go-static coverage-go check-ui

check-go-static:
	@unformatted=$$(gofmt -l api) || exit 1; \
		if [ -n "$$unformatted" ]; then \
			printf '请用 gofmt 格式化：\n%s\n' "$$unformatted"; \
			exit 1; \
		fi
	go vet ./...

# 同次请求覆盖率时复用前端覆盖率测试，测试结束后再写入同一 .next 目录构建。
check-ui: $(if $(filter verify coverage coverage-ui,$(MAKECMDGOALS)),coverage-ui,test-ui)
	npm --prefix frontend run format:check
	npm --prefix frontend run build
	npm --prefix frontend run typecheck

test-ui:
	npm --prefix frontend test

# 路由集成测试依赖 PostgreSQL，不能用跳过数据库的结果生成覆盖率基线。
coverage: coverage-go coverage-ui

# 跨包插桩才能统计路由测试实际经过的服务、存储和仓储。
coverage-go: require-test-db
	mkdir -p coverage
	@packages=$$(go list ./...) || exit 1; \
		cover_packages=$$(printf '%s\n' "$$packages" | grep -v '/api/testutil/' | paste -sd, -); \
		go test -count=1 -race -covermode=atomic -coverpkg="$$cover_packages" \
			-coverprofile=coverage/go.out ./...
	grep -Eq '^github.com/sunqirui1987/pi-las/api/.+\.go:.* [1-9][0-9]*$$' coverage/go.out
	go tool cover -func=coverage/go.out > coverage/go-functions.txt
	tail -n 1 coverage/go-functions.txt
	go tool cover -html=coverage/go.out -o coverage/go.html

# 在仓库根目录生成 LCOV，路径与 GitHub 上的 TypeScript 源码一致。
coverage-ui:
	npm --prefix frontend run test:coverage
	grep -Eq '^SF:frontend/src/.+\.tsx?$$' coverage/frontend/lcov.info
	grep -Eq '^DA:[0-9]+,[1-9]' coverage/frontend/lcov.info

# 使用本地 PostgreSQL 验证路由与持久化，测试自行创建和清理临时 schema。
require-test-db:
	@test -n "$$PILAS_TEST_DATABASE_URL" || { printf '%s\n' '请设置 PILAS_TEST_DATABASE_URL 指向本地 PostgreSQL'; exit 1; }

test-db: require-test-db
	go test -count=1 -v ./api/cmd/internal/gateway ./api/cmd/configure ./api/cmd/recover-admin ./api/cmd/cleandata ./api/cmd/load-test-data ./api/router ./api/migration

# 开发库只监听回环地址，迁移另外执行。
pg:
	docker compose --env-file /dev/null -f deploy/docker/compose.dev.yaml -f configs/postgres.yaml up -d --wait postgres

# 初始化空工作台或执行已声明的增量迁移，复核结构并登记新发布算子。
migrate:
	go run ./api/cmd/migrate

ui-install:
	npm --prefix frontend ci --no-audit --no-fund

# 验证文件往返、事务回滚及 JSON 画布执行，只使用临时库、合成视频和模拟云服务。
verify-workflows-mock: require-test-db
	go test -count=1 -v ./api/router -run '^TestWorkflow(JSON|Transfer|TransferRejection|TransferPrimary|ImportRollback)$$'

# 用户独立启动本地 ROS 2 发射服务。工作台启动和测试均不依赖此目标。
ros-publisher:
	docker run --rm --init -i --network host \
		-e ROS_DOMAIN_ID="$${ROS_DOMAIN_ID:-0}" -e FASTDDS_BUILTIN_TRANSPORTS=UDPv4 \
		-v "$(CURDIR)/frontend/public/samples/ros_publisher.py:/ros_publisher.py:ro" \
		ros:jazzy-ros-core python3 -u /ros_publisher.py

# 构建纯 Python wheel 后发布到控制台静态资源，避免引入运行时构建依赖。
training-sdk:
	uv build --wheel sdk/python --out-dir sdk/python/dist
	mkdir -p frontend/public/sdk
	cp sdk/python/dist/pilas_dataset-0.6.0-py3-none-any.whl frontend/public/sdk/

# 使用本机测试库、已下载的 SO-101 公开样例与已安装 wheel 的 Python 环境。
test-training-sdk: require-test-db
	python -m pytest -q sdk/python/tests
	go test -tags sdkcheck -count=1 -v ./api/router -run '^Test(Capture)?TrainingSDK$$'

# 只验证验收程序本身，不连接网关、云端或设备。
test-e2e:
	PYTHONPATH=sdk/python/src HF_HUB_OFFLINE=1 $(E2E_PYTHON) -m unittest discover -s scripts/e2e
