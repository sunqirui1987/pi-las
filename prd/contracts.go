// Package prd 内嵌发布的协议文档，供契约校验使用。
package prd

import _ "embed"

// Public 是客户 OpenAPI 文档。
//
//go:embed openapi.json
var Public []byte

// Service 是算子服务 OpenAPI 文档。
//
//go:embed operator-service.openapi.json
var Service []byte
