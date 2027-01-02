// 本文件将成员订阅请求转换为受限的录制计划。只有网关能选择运行程序、运行环境与 DDS 域。
package capture

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/internal/lerobot"
)

// Topic 是单个 ROS 2 订阅，标称频率用于封存时对齐帧。
type Topic struct {
	Key         string  `json:"key"`
	Action      bool    `json:"action,omitempty"`
	Topic       string  `json:"topic"`
	MessageType string  `json:"message_type"`
	Hz          float64 `json:"hz"`
}

// Launch 只包含接收参数，操作人和实际录制时间由服务端确定。
type Launch struct {
	RobotType string  `json:"robot_type,omitempty"`
	Task      string  `json:"task"`
	Name      string  `json:"name"`
	Device    string  `json:"device"`
	Seconds   int     `json:"seconds"`
	Streams   []Topic `json:"streams"`
}

// plan 使用设备协议的声明作为启动参数，避免维护两份通道定义。
type plan struct {
	// Begin 为接收器提供受校验的通道和现场编号。
	Begin
	Seconds int `json:"seconds"`
}

// ReceiverOptions 只暴露发射器匹配所需的域和标准消息类型。
type ReceiverOptions struct {
	ActionTypes []string `json:"action_types"`
	DomainID    int      `json:"domain_id"`
	Types       []string `json:"types"`
}

// ReceiverOptions 限定动态加载到随 ROS 2 安装的标准消息。
func (s *Service) ReceiverOptions() ReceiverOptions {
	return ReceiverOptions{
		DomainID:    s.domainID,
		ActionTypes: lerobot.ControlMessages(),
		Types: []string{
			"sensor_msgs/msg/JointState",
			"sensor_msgs/msg/Image",
			"sensor_msgs/msg/CompressedImage",
			"sensor_msgs/msg/Imu",
			"sensor_msgs/msg/LaserScan",
			"sensor_msgs/msg/PointCloud2",
			"sensor_msgs/msg/CameraInfo",
			"sensor_msgs/msg/NavSatFix",
			"sensor_msgs/msg/Joy",
			"geometry_msgs/msg/Twist",
			"geometry_msgs/msg/PoseStamped",
			"geometry_msgs/msg/WrenchStamped",
			"nav_msgs/msg/Odometry",
			"std_msgs/msg/String",
			"std_msgs/msg/Float64",
			"std_msgs/msg/Float32",
		},
	}
}

// LaunchROS 在回执事务中仅保存启动意图，避免回滚或重放时创建进程。
func (s *Service) LaunchROS(ctx context.Context, request Launch) (Summary, error) {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return Summary{}, err
	}
	id := domain.ID("rec_")
	if !validText(request.Name, 80) || !validText(request.Device, 80) {
		return Summary{}, invalid("device", "请填写采集和设备名称，各不超过 80 字")
	}
	if !validText(request.Task, 512) {
		return Summary{}, invalid("task", "请填写实际任务指令，最多 512 字")
	}
	if request.Seconds < 1 || request.Seconds > 3600 || len(request.Streams) < 1 || len(request.Streams) > 8 {
		return Summary{}, invalid("streams", "订阅 1 至 8 个话题，时长为 1 至 3600 秒")
	}
	begin := Begin{
		Header:    Header{Op: "begin", CaptureID: id},
		Device:    strings.TrimSpace(request.Device),
		RobotType: strings.TrimSpace(request.RobotType),
		Task:      strings.TrimSpace(request.Task),
		Clock:     "receiver_monotonic",
	}
	for _, topic := range request.Streams {
		stream := Stream{
			Key:         topic.Key,
			Kind:        "ros2",
			Encoding:    "cdr",
			Hz:          topic.Hz,
			Required:    true,
			MessageType: topic.MessageType,
			Topic:       topic.Topic,
		}
		if topic.Action {
			stream.Kind = "action"
			begin.Clock = "dds_source"
		}
		if !slices.Contains(s.ReceiverOptions().Types, stream.MessageType) {
			return Summary{}, invalid("streams", "订阅的消息类型不受支持")
		}
		begin.Streams = append(begin.Streams, stream)
	}
	if err := begin.validate(); err != nil {
		return Summary{}, err
	}
	data, err := json.Marshal(plan{Begin: begin, Seconds: request.Seconds})
	if err != nil {
		return Summary{}, err
	}
	row := entity.Capture{
		WorkspaceID: actor.WorkspaceID,
		ID:          id,
		CaptureID:   id,
		Owner:       actor.Subject,
		Device:      begin.Device,
		Name:        strings.TrimSpace(request.Name),
		State:       "STARTING",
		Plan:        data,
		ExpiresAt:   time.Now().Add(2 * time.Hour),
	}
	if err := s.repo.CreateCapture(ctx, &row); err != nil {
		return Summary{}, err
	}
	return summary(row), nil
}
