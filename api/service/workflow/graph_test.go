// Package workflow 验证草稿与发布阶段的图结构边界。
package workflow

import (
	"context"
	"errors"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// graphCatalog 提供不接触数据库的公开版本夹具。
type graphCatalog map[string]operator.Version

// Resolve 为图校验测试返回精确声明。
func (catalog graphCatalog) Resolve(_ context.Context, id, version string) (operator.Version, error) {
	item, ok := catalog[id+"@"+version]
	if !ok {
		return operator.Version{}, domain.Problem("NOT_FOUND", "operator_id", "算子版本不存在")
	}
	return item, nil
}

// TestValidateRegisteredDatasetContract 验证草稿可登记未执行版本，发布仍保持关闭。
func TestValidateRegisteredDatasetContract(t *testing.T) {
	datasetPort := operator.Port{
		DataType: operator.LeRobotDataset,
		Unit:     operator.DatasetUnit,
		Fields:   []string{"dataset_id", "snapshot_id", "format", "episode_count"},
		Required: true,
	}
	catalog := graphCatalog{
		"dataset@1": {
			ID: "dataset", Version: "1", Source: "PLATFORM", Availability: "UNAVAILABLE",
			Inputs: map[string]operator.Port{"input": datasetPort}, Outputs: map[string]operator.Port{"output": datasetPort},
		},
	}
	graph := Graph{Nodes: []Node{{ID: "dataset", OperatorID: "dataset", Version: "1"}}, Edges: []Edge{}}
	if _, err := Validate(context.Background(), graph, catalog, false); err != nil {
		t.Fatalf("未开放执行的 DATASET 算子应可保存草稿: %v", err)
	}
	if _, err := Validate(context.Background(), graph, catalog, true); err == nil {
		t.Fatal("未开放执行的 DATASET 算子不应发布")
	}

}

// TestValidateRetiredBuiltinGraph 验证草稿与发布都不能继续使用退役版本。
func TestValidateRetiredBuiltinGraph(t *testing.T) {
	builtins := operator.Builtins()
	graph := Graph{Nodes: []Node{{ID: "reader", OperatorID: operator.Read, Version: "1"}}, Edges: []Edge{}}
	for _, complete := range []bool{false, true} {
		_, err := Validate(t.Context(), graph, builtinCatalog{builtins}, complete)
		var problem *domain.Error
		if !errors.As(err, &problem) || problem.Code != "INVALID_GRAPH" || problem.Field != "reader" {
			t.Fatalf("退役节点应定位到不可用版本: %v", err)
		}
	}
}

// builtinCatalog 复用真实内置目录验证退役条目。
type builtinCatalog struct {
	catalog *operator.Catalog
}

// Resolve 适配完整内置目录供退役图测试使用。
func (catalog builtinCatalog) Resolve(_ context.Context, id, version string) (operator.Version, error) {
	return catalog.catalog.Get(id, version)
}
