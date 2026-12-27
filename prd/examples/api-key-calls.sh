#!/bin/sh
set -eu

# 客户正式运行协议示例。路由与 OpenAPI 已接入；真实云部署尚未验收。
curl -X POST "$PI_LAS_API_ORIGIN/v1/operators/$OPERATOR_ID/versions/$OPERATOR_VERSION/runs" \
  -H "Authorization: Bearer $PI_LAS_API_KEY" \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $OPERATOR_RUN_KEY" \
  --data '{"dataset_id":"'"$DATASET_ID"'","target_dataset_id":"'"$TARGET_DATASET_ID"'","confirm_external":true,"parameters":{"fps":4}}'

# 将 202 回执中的 run_id 赋给 RUN_ID，再用同一个通用 API Key 查询。
curl "$PI_LAS_API_ORIGIN/v1/runs/$RUN_ID" \
  -H "Authorization: Bearer $PI_LAS_API_KEY"

# 真实工作流同样提交完整输入和 TARGET。
curl -X POST "$PI_LAS_API_ORIGIN/v1/workflows/$WORKFLOW_ID/runs" \
  -H "Authorization: Bearer $PI_LAS_API_KEY" \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $WORKFLOW_RUN_KEY" \
  --data '{"workflow_version":'"$WORKFLOW_VERSION"',"dataset_id":"'"$DATASET_ID"'","target_dataset_id":"'"$TARGET_DATASET_ID"'","confirm_external":true}'
