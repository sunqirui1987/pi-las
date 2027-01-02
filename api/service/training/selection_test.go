// 本文件验证整批划分和不同结构分组，不依赖外部存储。
package training

import "testing"

// TestGlobalSplit 逐来源检查已排除副本不会再进入任意一组。
func TestGlobalSplit(t *testing.T) {
	for _, tc := range []struct{ count, percent, want int }{{10, 20, 2}, {1, 50, 0}, {2, 1, 1}, {3, 50, 2}, {10, 0, 0}} {
		plan := Plan{ValidationPercent: tc.percent, Horizon: 1}
		for range tc.count {
			plan.Sources = append(plan.Sources, Source{Groups: []int{1, 0}, Train: []int{0}, Excluded: []int{1}, Lengths: []int64{10, 10}})
		}
		plan.split(1)
		validation := 0
		for _, src := range plan.Sources {
			if len(src.Train)+len(src.Validation) != 1 || len(src.Excluded) != 1 || src.Excluded[0] != 1 {
				t.Fatal("示范重复或遗漏")
			}
			validation += len(src.Validation)
		}
		if validation != tc.want || len(plan.Issues) > 0 {
			t.Fatalf("整批 %d 条预留 %d%% 时得到 %d 条验证示范", tc.count, tc.percent, validation)
		}
	}
}

// TestGroupSplit 混合工作流中的单独机型必须留在训练集，验证示范不能借用另一组的统计。
func TestGroupSplit(t *testing.T) {
	plan := Plan{ValidationPercent: 50, Horizon: 1, Sources: []Source{
		{Groups: []int{1, 2, 1, 3}, Train: []int{0, 1, 2, 3}, Lengths: []int64{3, 3, 3, 3}},
	}}
	plan.split(3)
	if len(plan.Sources[0].Train) != 3 || len(plan.Sources[0].Validation) != 1 || plan.Sources[0].Validation[0] != 2 {
		t.Fatal("不同机型被混合统计或未保留独立训练样本")
	}
}
