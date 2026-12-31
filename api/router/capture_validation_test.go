// 本文件通过真实设备路由验证无效报文不会推进分片检查点或提前发布数据集。
package router_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/capture"
)

// TestCaptureValidation 从空授权到封存逐步提交错误报文，最后用正确清单恢复。
func TestCaptureValidation(t *testing.T) {
	routes := assembleTestRoutes(t, newMemberTestDatabase(t), newManagedBucket(newEpisodeStorage(t)))
	token := "pi_capture_" + strings.Repeat("c", 64)
	form := `{"name":"测力","token":"` + token + `"}`
	for _, bad := range []string{
		`{"name":"测力","token":"invalid"}`,
		strings.Replace(form, "测力", " ", 1),
		strings.Replace(form, "name", "unknown", 1),
	} {
		requireStatus(t, call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "invalid", bad), 400)
	}
	created := call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "new", form)
	item := workflowResponse[capture.Summary](t, created, 201)
	path := capturesPath + "/" + item.ID
	requireStatus(t, call(routes, "POST", path+"/register", consoleToken, consoleOrigin, "register", `{"name":"未封存"}`), 404)
	requireStatus(t, call(routes, "POST", path+"/receiver", consoleToken, consoleOrigin, "start", `{"action":"start"}`), 400)
	requireStatus(t, call(routes, "POST", path+"/receiver", consoleToken, consoleOrigin, "stop", `{"action":"stop"}`), 409)

	// 每个报文独立受理，避免复用幂等键时由键冲突掩盖协议错误。
	index := 0
	send := func(data string, status int) {
		t.Helper()
		index++
		res := call(routes, "POST", devicePath, token, "", fmt.Sprintf("event-%d", index), data)
		requireStatus(t, res, status)
	}
	send(queryForce, 200)
	for _, invalid := range []string{
		"[]", `{"op":1}`, `{"op":"other"}`, `{"op":"status","extra":1}`,
		`{"op":"status","capture_id":"bad/id"}`, `{"op":"begin","owner":"user"}`,
		strings.Replace(beginForce, "{", `{"device":" ",`, 1),
		strings.Replace(beginForce, "{", `{"recorded_at":"1969-01-01T00:00:00Z",`, 1),
		strings.Replace(beginForce, "collector_monotonic", "bad clock", 1),
		strings.Replace(beginForce, "true", "false", 1),
		strings.Replace(beginForce, "jsonl", "text", 1),
		strings.Replace(beginForce, "float32", "boolean", 1),
	} {
		send(invalid, 400)
	}
	send(beginForce, 201)
	send(strings.Replace(beginForce, "夹爪测力", "变更", 1), 409)
	send(strings.Replace(queryForce, "trial-008", "other", 1), 409)
	send(`{"op":"abort","capture_id":"trial-008","reason":"other"}`, 409)
	part := forcePart(0, 1)
	send(strings.Replace(part, "trial-008", "other", 1), 409)
	send(strings.Replace(part, "grip_force", "other", 1), 400)
	send(strings.Replace(part, `"start_ns":"0"`, `"start_ns":"00"`, 1), 400)
	for _, row := range []string{
		`{"t_ns":"0","values":[null]}`,
		`{"t_ns":"0","values":[1e40]}`,
		`{"t_ns":"0","values":[1,2]}`,
		`{"t_ns":"1000000000","values":[1]}`,
	} {
		line := row + "\n"
		body := fmt.Sprintf(`{"op":"part","capture_id":"trial-008","key":"grip_force","seq":0,"start_ns":"0","end_ns":"1000000000","samples":1,"sha256":"%s","jsonl":%q}`, digest(line), line)
		send(body, 422)
	}
	send(part, 200)
	send(strings.Replace(part, `"seq":0`, `"seq":1`, 1), 409)
	send(forcePart(1, 2), 200)
	progress := workflowResponse[capture.Reply](t, call(routes, "POST", devicePath, token, "", "", queryForce), 200)
	if len(progress.Streams) != 1 || len(progress.Streams[0].Ranges) != 1 || progress.Streams[0].Ranges[0] != [2]int{0, 2} || progress.Streams[0].Samples != 2 {
		t.Fatal("无效分片改变了连续区间或确认样本数")
	}
	send(strings.Replace(finishForce, "[]", "[{}]", 1), 400)
	send(strings.Replace(finishForce, "grip_force", "other", 1), 400)
	send(strings.Replace(finishForce, `"parts":2`, `"parts":0`, 1), 400)
	send(strings.Replace(finishForce, "2000000000", "1", 1), 409)
	send(strings.Replace(finishForce, `"samples":2`, `"samples":3`, 1), 409)
	send(finishForce, 200)
	requireStatus(t, call(routes, "GET", path+"/download", consoleToken, "", "", ""), 200)
}
