// 本文件校验预检组与输入视角、检测项和方舟窗口之间的约束。
package precheck

import (
	"encoding/json"
	"slices"
	"strings"
)

// presetItems 限制每组可选择的内置检测项，自定义检查不使用此列表。
var presetItems = map[string][]string{
	"video_basic_v2":    {"blackScreen", "whiteScreen", "solidColor", "underexposure", "overexposure", "opticalDegradation", "videoFlicker", "videoFreeze", "videoIntegrity", "videoShake", "padding", "localBlur"},
	"fisheye":           {"fisheyeView"},
	"hand_activity_v2":  {"handCountZero", "handCountOne", "handCountMoreThanTwo", "handAtFrameEdge"},
	"multi_view_timing": {"timestampOrder", "frameGap", "frameCadence", "viewStartOffset", "viewTimeOffset", "viewOffsetJump", "viewClockDrift", "viewCoverage"},
	"video_corruption":  {"videoCorruption"},
	"imu_quality":       {"imuSamplingGap", "imuRapidRotation", "imuSuspectedVerticalDisplacement"},
}

// checkGroup 限制共享选择条件，不截断模型、提示或细分阈值。
type checkGroup struct {
	Type    string   `json:"type"`
	Views   []string `json:"view_ids"`
	Include []string `json:"include"`
	Options []struct {
		Name  string   `json:"name"`
		Query string   `json:"query"`
		FPS   *float64 `json:"fps"`
	} `json:"options"`
	FPS     *float64 `json:"fps"`
	Window  float64  `json:"window_seconds"`
	Overlap float64  `json:"overlap_seconds"`
}

// validGroups 校验同类组的唯一性、视角引用、预设名称和规则窗口。
func validGroups(groups []json.RawMessage, views map[string]bool, hasIMU, custom bool) bool {
	seen := map[string]bool{}
	for _, raw := range groups {
		group := checkGroup{Window: 10, Overlap: 2}
		if json.Unmarshal(raw, &group) != nil || strings.TrimSpace(group.Type) == "" || seen[group.Type] {
			return false
		}
		seen[group.Type] = true
		if !group.validSources(views, hasIMU, custom) || !group.validOptions(custom) {
			return false
		}
	}
	return true
}

// validSources 区分普通视频和 MCAP 视角，IMU 组不引用视频。
func (g *checkGroup) validSources(views map[string]bool, hasIMU, custom bool) bool {
	if !custom && g.Type == "imu_quality" {
		return hasIMU && g.Views == nil
	}
	if len(views) == 0 {
		return false
	}
	timing := !custom && g.Type == "multi_view_timing"
	if timing && len(g.Views) == 0 {
		for _, mcap := range views {
			if !mcap {
				return false
			}
		}
	}
	used := map[string]bool{}
	for _, id := range g.Views {
		mcap, ok := views[id]
		if !ok || used[id] || (timing && !mcap) {
			return false
		}
		used[id] = true
	}
	return true
}

// validOptions 仅检查已声明的组和规则，具体指标阈值由 LAS 检查。
func (g *checkGroup) validOptions(custom bool) bool {
	allowed := presetItems[g.Type]
	if custom {
		if len(g.Options) == 0 || g.Overlap < 0 || g.Overlap >= g.Window || (g.FPS != nil && *g.FPS <= 0) {
			return false
		}
	} else if allowed == nil {
		return false
	}
	included := map[string]bool{}
	for _, name := range g.Include {
		if included[name] || !slices.Contains(allowed, name) {
			return false
		}
		included[name] = true
	}
	names := map[string]bool{}
	for _, option := range g.Options {
		if names[option.Name] || (option.FPS != nil && *option.FPS <= 0) {
			return false
		}
		names[option.Name] = true
		if !custom && !slices.Contains(allowed, option.Name) {
			return false
		}
		if custom && (strings.TrimSpace(option.Name) == "" || strings.TrimSpace(option.Query) == "" || option.Name == "_unknown" || option.Name == "_review") {
			return false
		}
	}
	return true
}
