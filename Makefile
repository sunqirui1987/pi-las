# PI-LAS 本地入口；Go 默认读取 configs/config.yaml。
.PHONY: test check verify check-go check-go-static check-ui require-test-db test-db run pg migrate ui-install ui

test:
	go test ./...

# 不启动服务；提供本地 PostgreSQL 连接时也执行数据库用例。
check: check-go check-ui

# 完整验收要求本地 PostgreSQL，全部 Go 用例带竞态检测且不使用缓存。
verify: require-test-db check-go-static check-ui
	go test -count=1 -race ./...

check-go: check-go-static
	go test ./...

check-go-static:
	@unformatted=$$(gofmt -l api) || exit 1; \
		if [ -n "$$unformatted" ]; then printf '请用 gofmt 格式化：\n%s\n' "$$unformatted"; exit 1; fi
	go vet ./...

check-ui:
	npm --prefix frontend run format:check
	npm --prefix frontend test
	npm --prefix frontend run build
	npm --prefix frontend run typecheck

# 使用本地 PostgreSQL 验证路由与持久化，测试自行创建和清理临时 schema。
require-test-db:
	@test -n "$$PILAS_TEST_DATABASE_URL" || { printf '%s\n' '请设置 PILAS_TEST_DATABASE_URL 指向本地 PostgreSQL'; exit 1; }

test-db: require-test-db
	go test -count=1 -v ./api/cmd/internal/gateway ./api/router ./api/migration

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

# 开发库只监听回环地址，迁移另外执行。
pg:
	docker compose --env-file /dev/null -f deploy/compose.dev.yaml -f configs/postgres.yaml up -d --wait postgres

# 初始化空工作台 schema，或校验当前结构并登记新发布算子。
migrate:
	go run ./api/cmd/migrate

ui-install:
	npm --prefix frontend ci
