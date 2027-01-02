// 本文件按整批去重结果分配验证示范，保留各机型独立的训练统计。
package training

// split 每种结构按全批唯一示范数计算验证名额，从末尾取整条示范。
func (p *Plan) split(groups int) {
	remaining := make([]int, groups+1)
	for _, src := range p.Sources {
		for _, pos := range src.Train {
			remaining[src.Groups[pos]]++
		}
	}
	for group, total := range remaining {
		if total > 1 && p.ValidationPercent > 0 {
			remaining[group] -= max(1, (total*p.ValidationPercent+50)/100)
		}
	}
	var trainWindows, hasValidation, validationWindows bool
	for i := range p.Sources {
		src := &p.Sources[i]
		retained := src.Train
		src.Train = []int{}
		for _, pos := range retained {
			group := src.Groups[pos]
			if remaining[group] > 0 {
				remaining[group]--
				src.Train = append(src.Train, pos)
				trainWindows = trainWindows || src.Lengths[pos] >= int64(p.Horizon)
			} else {
				src.Validation = append(src.Validation, pos)
				hasValidation = true
				validationWindows = validationWindows || src.Lengths[pos] >= int64(p.Horizon)
			}
		}
		if groups == 1 {
			src.Groups = nil
		}
	}
	if p.Template == "python" {
		return
	}
	if !trainWindows {
		p.Issues = append(p.Issues, "没有足够长的训练示范，请减小动作步数")
	}
	if hasValidation && !validationWindows {
		p.Issues = append(p.Issues, "没有足够长的验证示范，请调整验证比例或动作步数")
	}
}
