# PI-LAS 本地开发与工程验收入口。
# 任一代理不可用时只尝试另一国内源，保留 Go 签名校验。
export GOPROXY := https://goproxy.cn|https://mirrors.aliyun.com/goproxy
export GOSUMDB := sum.golang.org https://goproxy.cn/sumdb/sum.golang.org

.PHONY: env run testdata demo
E2E_PYTHON ?= uv run --no-project --python 3.12 --with-requirements scripts/e2e/requirements.txt
DEMO_PYTHON = PYTHONPATH=sdk/python/src HF_HUB_OFFLINE=1 $(E2E_PYTHON)

# 显式生成本机配置、准备开发库并同步平台管理，不把 .env 引入 Make 或网关环境。
env:
	@uv run --no-project --python 3.12 --with requests --with pyyaml scripts/e2e/settings.py

run:
	go run ./api/cmd/server --dev$(if $(filter --force,$(MAKECMDGOALS)), --force)

# --force 只传给 Go 网关，不允许接管前端监听。
ifneq ($(filter run,$(MAKECMDGOALS)),)
.PHONY: --force
--force:
	@:
endif

# 构建真实样例索引，不登录、不上传、不启动工作流。
testdata:
	@bash install.sh --download-test-data
	@$(DEMO_PYTHON) scripts/e2e/samples.py

# 只在显式执行且能交互登录时运行。验收程序调用同一个构建器重新验证全部文件。
demo:
	@test -t 0 || { echo '请在交互终端执行 make demo'; exit 1; }
	@bash install.sh --download-test-data
	@$(DEMO_PYTHON) scripts/e2e/verify.py

include scripts/maintenance.mk
