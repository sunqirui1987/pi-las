package authz

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
)

// TestRequireProjectTokenBoundary 验证统一客户能力不包含控制台编辑，执行链可显式附加内部读取。
func TestRequireProjectTokenBoundary(t *testing.T) {
	client := auth.Identity{Subject: "client", Kind: auth.ProjectToken, Actions: []string{ExecuteClient}}
	ctx := auth.WithIdentity(t.Context(), client)
	if _, err := Require(ctx, ExecuteClient); err != nil {
		t.Fatal("统一客户身份应能运行工作流", err)
	}
	if _, err := Require(ctx, EditWorkflow); err == nil {
		t.Fatal("客户身份不能编辑控制台草稿")
	}
	if _, err := Require(ctx, ReadDataset); err == nil {
		t.Fatal("Bearer 身份本身不能读取控制台数据集")
	}
	if _, err := Require(ctx, PublishWorkflow); err == nil {
		t.Fatal("统一客户能力不能发布工作流")
	}
	client.Actions = []string{ExecuteClient, ReadWorkflow, ReadDataset}
	ctx = auth.WithIdentity(t.Context(), client)
	if _, err := Require(ctx, ReadWorkflow); err != nil {
		t.Fatal("执行链显式建立的工作流读取上下文应当有效", err)
	}
	if _, err := Require(ctx, ReadDataset); err != nil {
		t.Fatal("执行链显式建立的内部读取上下文应当有效", err)
	}
}

// TestRequireConsoleRunAction 验证控制台运行使用独立账号动作。
func TestRequireConsoleRunAction(t *testing.T) {
	member := auth.Identity{Subject: "member", Kind: auth.ConsoleSession, Actions: []string{RunWorkflow}}
	if _, err := Require(auth.WithIdentity(t.Context(), member), RunWorkflow); err != nil {
		t.Fatal("控制台成员应能使用账号赋予的运行能力", err)
	}
}
