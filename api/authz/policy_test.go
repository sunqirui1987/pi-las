package authz

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
)

// TestRequireClientTokenBoundary 验证客户令牌不能借动作名称取得控制台访问权。
func TestRequireClientTokenBoundary(t *testing.T) {
	client := auth.Identity{Subject: "client", Kind: auth.ClientToken, Actions: []string{ExecuteClient, ReadDataset, ReadOperator}}
	ctx := auth.WithIdentity(t.Context(), client)
	if _, err := Require(ctx, ExecuteClient); err != nil {
		t.Fatal("客户令牌应可执行算子", err)
	}
	for _, action := range []string{ReadDataset, RegisterDataset, ReadOperator} {
		if _, err := Require(ctx, action); err == nil {
			t.Fatalf("客户令牌取得控制台权限 %s", action)
		}
	}
}
