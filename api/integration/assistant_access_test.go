// 本文件验证停止或撤权后，迟到的七牛工具请求不再产生候选或回传。
package integration_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"gorm.io/gorm"
)

// TestAssistantPendingToolAccess 用明确的流同步点，在工具到达前停止轮次或停用账号。
func TestAssistantPendingToolAccess(t *testing.T) {
	for _, test := range []struct {
		name           string
		revoke         bool
		state          string
		wantInterrupts int32
	}{
		{name: "stop", state: assistant.Stopped, wantInterrupts: 1},
		{name: "revoke", revoke: true, state: assistant.Failed},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := newMemberTestDatabase(t)
			manager := assistantTestAccount(t, db, "manager", account.PlatformAdmin)
			editor := &http.Cookie{Name: auth.SessionCookie, Value: consoleToken}
			messages := make(chan struct{}, 1)
			resume := make(chan struct{})
			gate := &agentToolGate{messages: messages, resume: resume}
			_, upstream := mockManagedAgents(t, gate)
			routes := assembleAssistantTestRoutes(t, db, nil, upstream)
			input := assistant.SettingsInput{
				BaseURL: testAgentOrigin, APIKey: fakeAgentKey,
			}
			configured := accountCall(routes, http.MethodPut, agentSettingsPath, manager, consoleOrigin, encodeAssistantTest(t, input))
			requireStatus(t, configured, http.StatusOK)
			bindTestAssistant(t, db)
			const list = "/internal/workflows"
			draft := createNamedWorkflow(t, routes, list, "pending-tool")
			path := list + "/" + draft.ID + "/assistant"
			turn := beginAssistantTurn(t, routes, path, editor, assistant.TurnInput{
				MessageID: "pending-tool", Text: "添加读取节点", Revision: 1,
			}, http.StatusAccepted)
			select {
			case <-messages:
			case <-time.After(5 * time.Second):
				t.Fatal("模拟七牛未收到本轮消息")
			}
			turnPath := path + "/turns/" + turn.ID
			if test.revoke {
				removed := accountCall(routes, http.MethodPatch, "/internal/admin/users/alpha", manager, consoleOrigin, `{"disabled":true}`)
				requireStatus(t, removed, http.StatusNoContent)
				requireStatus(t, accountCall(routes, http.MethodGet, turnPath+"/events", editor, "", ""), http.StatusUnauthorized)
			} else {
				stopped := accountCall(routes, http.MethodPost, turnPath+"/stop", editor, consoleOrigin, "")
				requireStatus(t, stopped, http.StatusNoContent)
			}
			close(resume)
			row := waitForAssistantTerminal(t, db, turn.ID)
			if row.State != test.state || strings.Contains(string(row.Events), "candidate_id") {
				t.Fatalf("轮次应结束且没有候选，状态为 %q，预期 %q", row.State, test.state)
			}
			if gate.results.Load() != 0 || gate.interrupts.Load() != test.wantInterrupts {
				t.Fatalf("上游收到 %d 条工具结果、%d 条中断", gate.results.Load(), gate.interrupts.Load())
			}
		})
	}
}

// waitForAssistantTerminal 在独立测试 schema 中等待后台事务提交，不依赖已被撤销的会话。
func waitForAssistantTerminal(t *testing.T, db *gorm.DB, turnID string) entity.AssistantTurn {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	interval := time.NewTicker(20 * time.Millisecond)
	defer interval.Stop()
	for {
		var row entity.AssistantTurn
		if err := db.WithContext(t.Context()).Where("project = ? AND id = ?", domain.WorkspaceID, turnID).Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.State != assistant.Running {
			return row
		}
		select {
		case <-deadline.C:
			t.Fatal("助手没有提交终态")
		case <-interval.C:
		}
	}
}
