# PI-LAS 本地开发与工程验收入口。
# 任一代理不可用时只尝试另一国内源，保留 Go 签名校验。
export GOPROXY := https://goproxy.cn|https://mirrors.aliyun.com/goproxy
export GOSUMDB := sum.golang.org https://goproxy.cn/sumdb/sum.golang.org

.PHONY: env run testdata demo cleandata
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

# 将公开实录补齐到七牛，回放并登记双路采集，不提交模型或 LAS。
testdata:
	@$(DEMO_PYTHON) scripts/e2e/verify.py --testdata

# 复用七牛原始登记与采集结果，运行全部画布和三组训练发布。
demo:
	@$(DEMO_PYTHON) scripts/e2e/verify.py

# 只清理数据集、工作流、算子任务和训练记录，保留采集与平台配置。
cleandata:
	@go run ./api/cmd/cleandata

include scripts/maintenance.mk
