/** 云目录补录设备和时间，始终以用户本地时区编辑，提交时固定 UTC 时刻。 */
import { useState } from "react";
import type { RecordingOrigin } from "../../adapters/datasets/datasets";

/** 保留浏览器时区偏移以便在日期控件内编辑原始时间。 */
function localTime(value?: string) {
  if (!value) {
    return "";
  }
  const date = new Date(value);
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 19);
}

/** 未填写或未修改时不覆盖原值，换绑需明确填入新来源信息。 */
export function useRecordingOrigin(original?: RecordingOrigin) {
  const [device, setDevice] = useState(original?.device ?? "");
  const [time, setTime] = useState(localTime(original?.recorded_at));
  const changed =
    device !== (original?.device ?? "") ||
    time !== localTime(original?.recorded_at);
  const origin: RecordingOrigin | undefined = changed
    ? {
        device: device.trim(),
        recorded_at: time ? new Date(time).toISOString() : undefined,
      }
    : undefined;
  return { device, time, origin, setDevice, setTime };
}

/** 云端只保存用户明确提供的采集信息。 */
export function RecordingOriginFields({
  device,
  time,
  onDevice,
  onTime,
}: {
  device: string;
  time: string;
  /** 修改采集端名称或型号。 */
  onDevice: (value: string) => void;
  /** 输入本地采集起始时间。 */
  onTime: (value: string) => void;
}) {
  return (
    <>
      <label className="dataset-import-field">
        采集设备（可选）
        <input
          maxLength={100}
          value={device}
          placeholder="设备名称或编号"
          onChange={(event) => onDevice(event.target.value)}
        />
      </label>
      <label className="dataset-import-field">
        录制时间（本地，可选）
        <input
          type="datetime-local"
          step={1}
          value={time}
          onChange={(event) => onTime(event.target.value)}
        />
      </label>
    </>
  );
}
