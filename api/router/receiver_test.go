// 本文件用真实控制台路由与 PostgreSQL 验证进程启动前的权限、派发和失联回收。
package router_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestReceiverRecovery 确保并发网关只领取一次，过期进程不能在恢复后续写。
func TestReceiverRecovery(t *testing.T) {
	ctx := t.Context()
	db := newMemberTestDatabase(t).WithContext(ctx)
	routes := assembleTestRoutes(t, db, newEpisodeStorage(t))
	const path = capturesPath + "/ros2"
	const body = `{"name":"关节","task":"闭合夹爪","device":"arm","seconds":60,"streams":[{"key":"target","topic":"/joint_states","message_type":"sensor_msgs/msg/JointState","hz":20,"action":true}]}`
	requireStatus(t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	requireStatus(t, call(routes, "POST", path, publicToken, consoleOrigin, "launch", body), 401)
	requireStatus(t, call(routes, "POST", path, consoleToken, "https://other.test", "launch", body), 403)
	for _, invalid := range []string{
		strings.Replace(body, "闭合夹爪", " ", 1),
		strings.Replace(body, "target", "bad key", 1),
		strings.Replace(body, "JointState", "Image", 1),
		strings.Replace(body, "sensor_msgs", "private_package", 1),
		strings.Replace(body, "/joint_states", "/invalid topic", 1),
		strings.Replace(body, "60", "3601", 1),
		strings.Replace(body, "{", `{"simulation":true,`, 1),
		strings.Replace(body, "{", `{"command":"publish",`, 1),
	} {
		requireStatus(t, call(routes, "POST", path, consoleToken, consoleOrigin, "invalid", invalid), 400)
	}
	launch := call(routes, "POST", path, consoleToken, consoleOrigin, "launch", body)
	requireStatus(t, launch, 202)
	var item capture.Summary
	if json.Unmarshal(launch.Body.Bytes(), &item) != nil || !item.Managed || item.State != "STARTING" {
		t.Fatal("订阅请求未保存为待启动计划")
	}
	if item.Name != "关节" || item.Task != "闭合夹爪" || len(item.Topics) != 1 || item.Topics[0].Key != "target" || !item.Topics[0].Action || item.Topics[0].Topic != "/joint_states" || item.Topics[0].MessageType != "sensor_msgs/msg/JointState" {
		t.Fatal("成员无法核对实际订阅的话题和消息类型")
	}
	replay := call(routes, "POST", path, consoleToken, consoleOrigin, "launch", body)
	requireStatus(t, replay, 202)
	if !strings.Contains(replay.Body.String(), item.ID) {
		t.Fatal("重放启动请求创建了新计划")
	}
	requireStatus(t, call(routes, "POST", path, consoleToken, consoleOrigin, "launch", strings.Replace(body, "60", "30", 1)), 409)
	repo := store.NewCaptureRepository(store.NewDatabase(db))
	var workers sync.WaitGroup
	claimed := make(chan entity.Capture, 5)
	for range 5 {
		workers.Go(func() {
			row, err := repo.ClaimReceiver(ctx)
			if err != nil {
				t.Error(err)
			} else if row.ID != "" {
				claimed <- row
			}
		})
	}
	workers.Wait()
	if len(claimed) != 1 {
		t.Fatal("同一个接收进程必须只派发一次")
	}
	row := <-claimed
	if row.ID != item.ID || row.State != "LAUNCHING" {
		t.Fatal("启动前缺少派发检查点")
	}
	if _, err := repo.DeviceIdentity(ctx, auth.Identity{Kind: auth.APIKey, WorkspaceID: row.WorkspaceID, Subject: "client"}, row.ID); err == nil {
		t.Fatal("托管订阅不能使用设备入口")
	}
	if state, err := repo.RefreshReceiver(ctx, row); err != nil || state != "LAUNCHING" {
		t.Fatal("未能续租接收器")
	}
	query := db.Model(&entity.Capture{}).Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID)
	result := query.Update("state", "RECEIVING")
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("模拟订阅就绪失败")
	}
	stop := capturesPath + "/" + item.ID + "/receiver"
	requireStatus(t, call(routes, "POST", stop, consoleToken, consoleOrigin, "stop", `{"action":"stop"}`), 200)
	if state, err := repo.RefreshReceiver(ctx, row); err != nil || state != "STOPPING" {
		t.Fatal("进程未收到停止意图")
	}
	result = db.Model(&entity.Capture{}).Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Update("lease_until", time.Now().Add(-time.Minute))
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("模拟失联失败")
	}
	repo = store.NewCaptureRepository(store.NewDatabase(db))
	rows, err := repo.ReapReceivers(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != row.ID {
		t.Fatal("重启后未结算失联进程")
	}
	if _, err := repo.RefreshReceiver(ctx, row); err == nil {
		t.Fatal("过期进程不得续租")
	}
	if next, err := repo.ClaimReceiver(ctx); err != nil || next.ID != "" {
		t.Fatal("失联订阅不允许重新派发")
	}
	list := call(routes, "GET", capturesPath, consoleToken, "", "", "")
	requireStatus(t, list, 200)
	if !strings.Contains(list.Body.String(), `"failure":"INTERRUPTED"`) {
		t.Fatal("成员无法看到启动中断记录")
	}
}
