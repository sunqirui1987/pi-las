// 本文件定义业务算子和当前内置节点共用的数据集端口；Episode 只用于内部执行。
package operator

import "slices"

const (
	// LeRobotDataset 表示一个完整、已固定修订的 LeRobot V3 数据集。
	LeRobotDataset = "pi.lerobot.dataset@1"
	// DatasetUnit 表示数据集粒度，与内部调度的 SAMPLE 粒度不同。
	DatasetUnit = "DATASET"
)

// DatasetPort 返回业务算子输入和输出共用的数据集引用契约。
func DatasetPort() Port {
	return Port{
		DataType: LeRobotDataset,
		Unit:     DatasetUnit,
		Fields:   []string{"dataset_id", "snapshot_id", "format", "episode_count"},
		Required: true,
	}
}

// HasDatasetPorts 检查登记版本是否采用当前数据集契约；旧声明不会重新解释。
func (v Version) HasDatasetPorts() bool {
	in, input := v.Inputs["input"]
	out, output := v.Outputs["output"]
	contract := DatasetPort()
	return len(v.Inputs) == 1 && len(v.Outputs) == 1 && input && output &&
		matchesDatasetPort(in, contract) && matchesDatasetPort(out, contract)
}

// matchesDatasetPort 要求每个公开字段都存在且与协议顺序一致。
func matchesDatasetPort(port, contract Port) bool {
	return port.Required && port.DataType == contract.DataType && port.Unit == contract.Unit && slices.Equal(port.Fields, contract.Fields)
}
