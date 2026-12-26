# PI-LAS 本地入口；Go 默认读取 configs/config.yaml。
.PHONY: test check check-go check-ui test-integration test-ui run pg migrate ui-install ui

test:
	go test ./...

# 默认检查不启动应用或数据库；集成验证需要单独提供环境。
check: check-go check-ui

check-go:
	@unformatted=$$(gofmt -l api contracts prd) || exit 1; \
		if [ -n "$$unformatted" ]; then printf '请用 gofmt 格式化：\n%s\n' "$$unformatted"; exit 1; fi
	go vet ./...
	go test ./...

check-ui:
	npm --prefix frontend run format:check
	npm --prefix frontend run build
	npm --prefix frontend run typecheck

# 强制指定测试库，并禁用缓存以实际验证本次数据库连接。
test-integration:
	@test -n "$$PILAS_TEST_DATABASE_URL" || { printf '%s\n' '请设置 PILAS_TEST_DATABASE_URL 指向专用测试库'; exit 1; }
	go test -count=1 -v ./api/cmd/server ./api/migration ./api/integration

# 仅连接调用方已启动的测试控制台，不自动启动或结束服务。
test-ui:
	npm --prefix frontend run test:e2e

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

# 按当前实体在配置的 PostgreSQL 库内同步结构。
migrate:
	go run ./api/cmd/migrate

ui-install:
	npm --prefix frontend ci
