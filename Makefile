# PI-LAS 本地入口；Go 默认读取 configs/config.yaml。
# 任一代理不可用时只尝试另一国内源，保留 Go 签名校验。
export GOPROXY := https://goproxy.cn|https://mirrors.aliyun.com/goproxy
export GOSUMDB := sum.golang.org https://goproxy.cn/sumdb/sum.golang.org

.PHONY: test check verify check-go check-go-static check-ui require-test-db test-db test_data load-test-data run config pg migrate ui-install ui

test:
	go test ./...

# 不启动服务；提供本地 PostgreSQL 连接时也执行数据库用例。
check: check-go check-ui

# 完整验收与覆盖率使用同一次测试，保留竞态检测和前端生产构建。
verify: require-test-db check-go-static check-ui coverage-go

check-go: check-go-static
	go test ./...

check-go-static:
	@unformatted=$$(gofmt -l api) || exit 1; \
		if [ -n "$$unformatted" ]; then printf '请用 gofmt 格式化：\n%s\n' "$$unformatted"; exit 1; fi
	go vet ./...

check-ui: coverage-ui
	npm --prefix frontend run format:check
	npm --prefix frontend run build
	npm --prefix frontend run typecheck

.PHONY: coverage coverage-go coverage-ui

# 路由集成测试依赖 PostgreSQL，不能用跳过数据库的结果生成覆盖率基线。
coverage: require-test-db coverage-go coverage-ui

# 跨包插桩才能统计路由测试实际经过的服务、存储和仓储。
coverage-go: require-test-db
	mkdir -p coverage
	go test -count=1 -race -covermode=atomic \
		-coverpkg="$$(go list ./... | grep -v '/api/testutil/' | paste -sd, -)" \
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
	go test -count=1 -v ./api/cmd/internal/gateway ./api/cmd/recover-admin ./api/cmd/load-test-data ./api/router ./api/migration

# 公开下载不需要工作台账号，导入命令另行验证成员。
test_data:
	@bash install.sh --download-test-data

# 从已下载的录制建立本地工作台样例，不启动服务器或运行算子。
load-test-data:
	go run ./api/cmd/load-test-data -config configs/config.yaml -samples test_data

# 两个入口共用同一开发会话，日志直接显示在当前终端。
run ui: dev

.PHONY: dev
dev:
	go run ./api/cmd/server --dev$(if $(filter --force,$(MAKECMDGOALS)), --force)

# --force 只传给 Go 网关，不允许接管前端监听。
ifneq ($(filter run ui,$(MAKECMDGOALS)),)
.PHONY: --force
--force:
	@:
endif

# 首次开发只复制缺少的样例，不覆盖本机账号、数据库连接和口令。
config:
	@umask 077 && for name in config postgres; do \
		if [ ! -e "configs/$$name.yaml" ]; then \
			cp -n "configs/$$name.example.yaml" "configs/$$name.yaml" || exit 1; \
		fi; \
	done

# 开发库只监听回环地址，迁移另外执行。
pg:
	docker compose --env-file /dev/null -f deploy/docker/compose.dev.yaml -f configs/postgres.yaml up -d --wait postgres

# 初始化空工作台或执行已声明的增量迁移，复核结构并登记新发布算子。
migrate:
	go run ./api/cmd/migrate

ui-install:
	npm --prefix frontend ci --no-audit --no-fund

.PHONY: verify-workflows-mock

# 验证文件往返、事务回滚及 JSON 画布执行，只使用临时库、合成视频和模拟云服务。
verify-workflows-mock: require-test-db
	go test -count=1 -v ./api/router -run '^TestWorkflow(JSON|Transfer|TransferRejection|TransferPrimary|ImportRollback)$$'

# 用户独立启动本地 ROS 2 发射服务。工作台启动和测试均不依赖此目标。
.PHONY: ros-publisher
ros-publisher:
	docker run --rm --init -i --network host \
		-e ROS_DOMAIN_ID="$${ROS_DOMAIN_ID:-0}" -e FASTDDS_BUILTIN_TRANSPORTS=UDPv4 \
		-v "$(CURDIR)/frontend/public/samples/ros_publisher.py:/ros_publisher.py:ro" \
		ros:jazzy-ros-core python3 -u /ros_publisher.py

.PHONY: training-sdk test-training-sdk
# 构建纯 Python wheel 后发布到控制台静态资源，避免引入运行时构建依赖。
training-sdk:
	uv build --wheel sdk/python --out-dir sdk/python/dist
	mkdir -p frontend/public/sdk
	cp sdk/python/dist/pilas_dataset-0.5.0-py3-none-any.whl frontend/public/sdk/

# 使用本机测试库、已下载的 SO-101 公开样例与已安装 wheel 的 Python 环境。
test-training-sdk: require-test-db
	python -m pytest -q sdk/python/tests
	go test -tags sdkcheck -count=1 -v ./api/router -run '^Test(Capture)?TrainingSDK$$'

.PHONY: verify-e2e test-e2e
# 交互式真实验收与日常离线检查分开，未确认前不导入、不登录、不调用模型。
E2E_PYTHON ?= uv run --no-project --python 3.12 --with-requirements scripts/e2e/requirements.txt
verify-e2e:
	@python3 scripts/e2e/confirm.py
	PYTHONPATH=sdk/python/src HF_HUB_OFFLINE=1 $(E2E_PYTHON) scripts/e2e/verify.py

# 只验证验收程序本身，不连接网关、云端或设备。
test-e2e:
	PYTHONPATH=sdk/python/src HF_HUB_OFFLINE=1 $(E2E_PYTHON) -m unittest discover -s scripts/e2e
