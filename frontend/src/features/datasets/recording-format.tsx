/** 云目录登记、补绑和换绑共用的格式选项与核对规则。 */
import { Feedback } from "../../components/feedback";
import { formatLabel } from "./dataset-metadata";

const recordingFormats = [
  {
    id: "",
    label: "自动识别",
    hint: "",
  },
  {
    id: "LEROBOT_V3",
    label: "LeRobot V3",
    hint: "选择包含 meta、data 和可选视频的 LeRobot V3 根目录。",
  },
  {
    id: "MCAP",
    label: "MCAP (.mcap)",
    hint: "选择包含 .mcap 文件的目录。ROS 2 录制请保留 metadata.yaml。",
  },
  {
    id: "SQLITE3",
    label: "ROS 2 / SQLite3 (.db3)",
    hint: "选择包含 .db3 文件的目录。请一并上传已有的 metadata.yaml。",
  },
  {
    id: "ROSBAG1",
    label: "ROS 1 bag (.bag)",
    hint: "支持 Float32、Float64 和 Twist 消息。请使用已封闭索引的 .bag 文件。",
  },
  {
    id: "HDF5",
    label: "HDF5 (.h5 / .hdf5)",
    hint: "每个目录一份数值轨迹，请在文件根属性或 pi_las.json 中提供 fps。",
  },
];

/** 对照预检识别出的格式，自动识别时接受实际结果。 */
export function mismatchedFormat(expected: string, actual?: string) {
  return Boolean(expected && actual && actual !== expected);
}

/** 只修改对输入的预期，工作流结果统一输出 LeRobot V3。 */
export function RecordingFormat({
  expected,
  actual,
  onChange,
}: {
  expected: string;
  actual?: string;
  /** 重置上一份提交反馈并更新输入格式。 */
  onChange: (format: string) => void;
}) {
  const hint = recordingFormats.find((item) => item.id === expected)?.hint;
  return (
    <>
      <label className="dataset-import-field">
        数据格式
        <select
          value={expected}
          onChange={(event) => {
            onChange(event.target.value);
          }}
        >
          {recordingFormats.map((item) => (
            <option key={item.id} value={item.id}>
              {item.label}
            </option>
          ))}
        </select>
      </label>

      {hint && (
        <p className="dataset-import-hint dataset-import-full">{hint}</p>
      )}
      {mismatchedFormat(expected, actual) && (
        <Feedback kind="error">
          目录实际为 {formatLabel(actual)}
          ，与所选格式不符。请切换数据格式或更换目录。
        </Feedback>
      )}
    </>
  );
}
