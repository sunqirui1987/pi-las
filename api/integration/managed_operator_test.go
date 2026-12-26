// 本文件用隔离数据库和显式七牛替身验证模型登记，不启动 Session。
package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// registrationProvisioner 记录各阶段次数，避免测试向外网创建资源。
type registrationProvisioner struct {
	models, agents, environments int
	available                    bool
	name, model, prompt          string
}

// Models 提供确定的候选集合，供测试模拟原模型从目录下线。
func (p *registrationProvisioner) Models(context.Context) ([]string, error) {
	p.models++
	if p.available {
		return []string{"test/first", "test/selected"}, nil
	}
	return nil, errors.New("模拟目录不可用")
}

// Connect 首次明确拒绝创建环境，之后允许从 Agent 回执续办。
func (p *registrationProvisioner) Connect(context.Context) (operator.AgentConnection, error) {
	return operator.AgentConnection{
		BaseURL: testAgentOrigin,
		CreateAgent: func(_ context.Context, name, model, prompt string) (string, int, error) {
			p.agents++
			p.name, p.model, p.prompt = name, model, prompt
			if name == "结果未知" {
				return "", 0, errors.New("模拟连接中断")
			}
			return "agent_selected", 3, nil
		},
		CreateEnvironment: func(context.Context, string) (string, error) {
			p.environments++
			if p.environments == 1 {
				return "", operator.ErrProvisionRejected
			}
			return "env_selected", nil
		},
	}, nil
}

// TestManagedOperatorRegistration 验证显式选模、登记可见、续办及未知时不重派。
func TestManagedOperatorRegistration(t *testing.T) {
	db := newMemberTestDatabase(t)
	manager := assistantTestAccount(t, db, "manager", account.PlatformAdmin)
	provisioner := &registrationProvisioner{available: true}
	routes := assembleProvisioningRoutes(t, db, nil, nil, provisioner)
	const path = "/internal/admin/operators/managed"
	const body = `{"name":"视频理解","model_id":"test/selected","prompt":"仅按要求输出结果"}`
	models := accountCall(routes, "GET", path+"/models", manager, "", "")
	requireStatus(t, models, http.StatusOK)
	assertOperators(t, models.Body.String(), []string{"test/first", "test/selected"}, nil)
	missing := strings.Replace(body, "test/selected", "test/missing", 1)
	requireStatus(t, keyedConsolePost(routes, path, manager, consoleOrigin, "invalid-model", missing), http.StatusBadRequest)
	if provisioner.agents != 0 {
		t.Fatal("目录之外的模型不应派发到七牛")
	}
	requireStatus(t, keyedConsolePost(routes, path, manager, consoleOrigin, "operator", body), http.StatusBadRequest)
	if provisioner.name != "视频理解" || provisioner.model != "test/selected" || provisioner.prompt != "仅按要求输出结果" {
		t.Fatal("必须按算子表单创建 Agent")
	}
	provisioner.available = false
	result := keyedConsolePost(routes, path, manager, consoleOrigin, "operator", body)
	requireStatus(t, result, http.StatusCreated)
	assertOperators(t, result.Body.String(), []string{"UNAVAILABLE"}, []string{"test/selected", "agent_selected", "env_selected", "仅按要求输出结果"})
	version := registeredVersion(t, result)
	member := assistantTestAccount(t, db, "catalog-reader", account.User)
	directory := accountCall(routes, http.MethodGet, "/internal/operators", member, "", "")
	requireStatus(t, directory, http.StatusOK)
	assertOperators(t, directory.Body.String(), []string{version.ID, "视频理解", "UNAVAILABLE"}, []string{"test/selected", "agent_selected", "env_selected", "仅按要求输出结果"})
	var row entity.OperatorConfig
	if err := db.WithContext(t.Context()).Where("operator_id = ? AND version = ?", version.ID, version.Version).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	var config operator.InvocationConfig
	if err := json.Unmarshal(row.Endpoint, &config); err != nil || config.ModelID != provisioner.model || config.Prompt != provisioner.prompt || config.EnvironmentID != "env_selected" || config.AgentVersion != 3 {
		t.Fatal("未固定选中的模型和远端版本回执")
	}
	duplicate := keyedConsolePost(routes, path, manager, consoleOrigin, "operator", body)
	requireStatus(t, duplicate, http.StatusCreated)
	change := strings.Replace(body, "test/selected", "test/first", 1)
	requireStatus(t, keyedConsolePost(routes, path, manager, consoleOrigin, "operator", change), http.StatusConflict)
	if registeredVersion(t, duplicate).ID != version.ID || provisioner.agents != 1 || provisioner.environments != 2 || provisioner.models != 3 {
		t.Fatal("续办只能重试环境，重放不能再请求目录或创建资源")
	}
	provisioner.available = true
	unknown := strings.Replace(body, "视频理解", "结果未知", 1)
	for range 2 {
		result := keyedConsolePost(routes, path, manager, consoleOrigin, "unknown", unknown)
		requireStatus(t, result, http.StatusConflict)
		assertOperators(t, result.Body.String(), []string{"AGENT_CREATION_UNKNOWN"}, nil)
	}
	if provisioner.agents != 2 || provisioner.environments != 2 {
		t.Fatal("结果未知时不能重复创建或进入下一阶段")
	}
}
