// 本文件验证多路录制的调度隔离和失败收束。
package run

import (
	"slices"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// TestParallelBranches 在有空闲额度时优先调度其他分支，同一录制的后继仍须等待其上游。
func TestParallelBranches(t *testing.T) {
	steps := []entity.WorkflowRunStep{
		{NodeID: "a", Episode: 1, Status: runRunning},
		{NodeID: "a", Episode: 1, Status: runPending},
		{NodeID: "a", Episode: 2, Status: runPending},
		{NodeID: "child", Episode: 1, Status: runPending},
		{NodeID: "b", Episode: 1, Status: runPending},
	}
	parents := map[string][]string{"child": {"a"}}
	running, next, failed := readyBatch(steps, parents)
	if next != 4 || failed != -1 || !slices.Equal(running, []int{0}) {
		t.Fatal("未正确选择独立分支")
	}
	steps[0].Status = runCompleted
	steps[4].Status = runCompleted
	_, next, _ = readyBatch(steps, parents)
	if next != 1 {
		t.Fatal("同条录制的步骤发生乱序")
	}
	steps[1].Status = runCompleted
	steps[2].Status = runRunning
	_, next, _ = readyBatch(steps, parents)
	if next != 3 {
		t.Fatal("其他录制不应阻塞已就绪的下游")
	}
	steps[2].Status = runFailed
	_, _, failed = readyBatch(steps, parents)
	if failed != 2 {
		t.Fatal("未识别旁支失败")
	}
}

// TestJoinWaitsPerEpisode 两路反序完成时，只释放同一录制的下游，追加分支不等其他来源。
func TestJoinWaitsPerEpisode(t *testing.T) {
	steps := []entity.WorkflowRunStep{
		{NodeID: "a", Episode: 0, Status: runCompleted},
		{NodeID: "a", Episode: 1, Status: runRunning},
		{NodeID: "b", Episode: 0, Status: runRunning},
		{NodeID: "b", Episode: 1, Status: runCompleted},
		{NodeID: "child", Episode: 0, Status: runPending},
		{NodeID: "child", Episode: 1, Status: runPending},
	}
	parents := map[string][]string{"child": {"a", "b"}}
	if _, pending, _ := readyBatch(steps, parents); pending != -1 {
		t.Fatal("不能把不同录制的两项结果拼在一起")
	}
	steps[2].Status = runCompleted
	if _, pending, _ := readyBatch(steps, parents); pending != 4 {
		t.Fatal("录制 0 到齐后没有独立调度")
	}
	steps = append(steps[:4], entity.WorkflowRunStep{NodeID: "child", Episode: 2, Status: runPending})
	if _, pending, _ := readyBatch(steps, parents); pending != 4 {
		t.Fatal("追加录制不应等待不存在的前置步骤")
	}
}
