// 本文件检查双目模板中相机、布局和输出的关联，精确几何与源媒体匹配由 LAS 校验。
package depth

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator/las"
)

// pixelRegion 使用像素坐标和不包含右下边界的矩形。
type pixelRegion struct {
	X0 *int `json:"x0"`
	Y0 *int `json:"y0"`
	X1 int  `json:"x1"`
	Y1 int  `json:"y1"`
}

// matches 校验裁剪后画幅与标定尺寸一致。
func (r pixelRegion) matches(width, height int) bool {
	return r.X0 != nil && r.Y0 != nil && *r.X0 >= 0 && *r.Y0 >= 0 && r.X1-*r.X0 == width && r.Y1-*r.Y0 == height
}

// calibration 只提取基础标定与原始相机矫正所需的几何参数。
type calibration struct {
	Width       int         `json:"width"`
	Height      int         `json:"height"`
	Left        [][]float64 `json:"left_K"`
	Right       [][]float64 `json:"right_K"`
	Baseline    float64     `json:"baseline_mm"`
	Offset      float64     `json:"doffs_px"`
	LeftD       []float64   `json:"left_D"`
	RightD      []float64   `json:"right_D"`
	Rotation    [][]float64 `json:"rotation_right_from_left"`
	Translation []float64   `json:"translation_right_from_left_mm"`
}

// matrix3 校验相机和旋转矩阵维度。
func matrix3(rows [][]float64) bool {
	return len(rows) == 3 && len(rows[0]) == 3 && len(rows[1]) == 3 && len(rows[2]) == 3
}

// stereoOptions 返回是否使用拼接媒体，拒绝混用单目选项。
func stereoOptions(data json.RawMessage) (bool, error) {
	var options struct {
		Input struct {
			State       string      `json:"camera_state"`
			Model       string      `json:"camera_model_hint"`
			Calibration calibration `json:"calibration"`
			Layout      *struct {
				Mode  string      `json:"mode"`
				Left  pixelRegion `json:"left_roi"`
				Right pixelRegion `json:"right_roi"`
			} `json:"video_layout"`
		} `json:"input"`
		Process json.RawMessage `json:"process"`
		Output  json.RawMessage `json:"output"`
	}
	if err := las.Decode(data, &options); err != nil {
		return false, err
	}
	var output struct {
		Depth struct {
			Enabled bool `json:"enabled"`
		} `json:"depth"`
		Disparity struct {
			Enabled bool `json:"enabled"`
		} `json:"disparity"`
	}
	if json.Unmarshal(options.Output, &output) != nil || (!output.Depth.Enabled && !output.Disparity.Enabled) {
		return false, las.Invalid("双目 output 至少启用 depth 或 disparity")
	}
	camera := options.Input
	c := camera.Calibration
	if c.Width <= 0 || c.Height <= 0 || c.Baseline <= 0 || !matrix3(c.Left) || !matrix3(c.Right) {
		return false, las.Invalid("双目需提供标定宽高、左右内参和正数 baseline_mm")
	}
	switch camera.State {
	case "rectified":
	case "raw":
		count := map[string]int{"fisheye_kb4": 4, "pinhole_radtan": 5}[camera.Model]
		if count == 0 || len(c.LeftD) != count || len(c.RightD) != count || !matrix3(c.Rotation) || len(c.Translation) != 3 {
			return false, las.Invalid("原始双目需提供镜头模型、畸变系数、旋转矩阵和平移向量")
		}
	default:
		return false, las.Invalid("双目 camera_state 仅支持 rectified 或 raw")
	}
	layout := camera.Layout
	if layout == nil || layout.Mode == "separate" {
		return false, nil
	}
	left, right := layout.Left, layout.Right
	if layout.Mode != "packed" || !left.matches(c.Width, c.Height) || !right.matches(c.Width, c.Height) {
		return false, las.Invalid("拼接双目须提供与标定尺寸一致的 left_roi 和 right_roi")
	}
	if left.X1 > *right.X0 && right.X1 > *left.X0 && left.Y1 > *right.Y0 && right.Y1 > *left.Y0 {
		return false, las.Invalid("双目裁剪区域不能重叠")
	}
	return true, nil
}
