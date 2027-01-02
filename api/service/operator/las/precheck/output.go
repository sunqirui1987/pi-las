// 本文件在任务结算前核对本场景成功结果的必要字段。
package precheck

import (
	"encoding/json"
	"errors"
	"strings"
)

// report 同时定义成功回执必须包含的检查项和工作流允许公开的字段。
type report struct {
	Checks []struct {
		Type    string         `json:"type"`
		Summary map[string]int `json:"summary"`
		Items   []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"items"`
	} `json:"preset_checks"`
}

func readReport(data json.RawMessage) (report, error) {
	var r report
	invalid := errors.New("预检报告缺少检查类型、项目名称或状态")
	if json.Unmarshal(data, &r) != nil || len(r.Checks) == 0 {
		return report{}, invalid
	}
	for _, group := range r.Checks {
		if strings.TrimSpace(group.Type) == "" || len(group.Items) == 0 {
			return report{}, invalid
		}
		for _, item := range group.Items {
			if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Status) == "" {
				return report{}, invalid
			}
		}
	}
	return r, nil
}

// validResult 核对成功回执的必要字段，不改变上游原文。
func validResult(data json.RawMessage) bool {
	_, err := readReport(data)
	return err == nil
}
