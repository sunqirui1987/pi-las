/** 成员配置只读订阅，消息类型由网关能力限定。 */
import { Modal } from "../../components/modal";
import { Feedback } from "../../components/feedback";
import { useReceiver } from "./use-receiver";

/** 默认话题与下载的发布器匹配，可逐路修改、添加或移除。 */
export function ReceiverDialog({
  onStarted,
  onClose,
}: {
  /** 启动请求已提交，刷新列表。 */
  onStarted: () => void;
  /** 丢弃草稿。 */
  onClose: () => void;
}) {
  const { options, streams, busy, error, change, submit, add, remove } =
    useReceiver(onStarted);
  return (
    <Modal
      wide
      title="启动 ROS 2 接收器"
      busy={busy}
      onClose={onClose}
      description="网关将启动独立进程，只读订阅指定话题。请移除未发布的话题。"
    >
      {options.error && (
        <Feedback
          kind="error"
          action={
            <button type="button" onClick={options.retry}>
              重试
            </button>
          }
        >
          {options.error}
        </Feedback>
      )}
      {options.loading && <Feedback kind="loading">读取网关配置…</Feedback>}
      {options.value && (
        <form
          className="modal-form"
          onSubmit={(event) => {
            event.preventDefault();
            void submit(new FormData(event.currentTarget));
          }}
        >
          <div className="receiver-fields">
            <label>
              采集名称
              <input
                name="name"
                required
                data-initial-focus
                maxLength={80}
                placeholder="例如：抓取测试"
                disabled={busy}
              />
            </label>
            <label>
              采集设备
              <input
                name="device"
                required
                maxLength={80}
                placeholder="例如：机械臂 01"
                disabled={busy}
              />
            </label>
            <label>
              机器人型号（可选）
              <input
                name="robot_type"
                maxLength={100}
                placeholder="例如 so101_follower"
                disabled={busy}
              />
            </label>
            <label>
              时长（秒）
              <input
                name="seconds"
                required
                type="number"
                min={1}
                max={3600}
                defaultValue={60}
                disabled={busy}
              />
            </label>
          </div>
          <label>
            任务指令
            <input
              name="task"
              required
              maxLength={512}
              disabled={busy}
              placeholder="描述本次采集的目标"
            />
          </label>
          <div className="capture-row">
            <strong>订阅话题 · {streams.length} / 8</strong>
            <code>ROS_DOMAIN_ID={options.value.domain_id}</code>
            <button
              type="button"
              onClick={add}
              disabled={busy || streams.length >= 8}
            >
              添加话题
            </button>
          </div>
          {streams.map((stream, i) => (
            <div className="receiver-fields receiver-topic" key={i}>
              <label>
                通道名 / 机位
                <input
                  required
                  value={stream.key}
                  maxLength={80}
                  pattern="[a-zA-Z0-9_\-]+"
                  disabled={busy}
                  placeholder="如 wrist"
                  onChange={(event) => change(i, { key: event.target.value })}
                />
              </label>
              <label>
                话题 {i + 1}
                <input
                  required
                  value={stream.topic}
                  maxLength={255}
                  disabled={busy}
                  placeholder="/joint_states"
                  onChange={(event) => change(i, { topic: event.target.value })}
                />
              </label>
              <label>
                消息类型
                <select
                  disabled={busy}
                  value={stream.message_type}
                  onChange={(event) =>
                    change(i, {
                      message_type: event.target.value,
                      action: undefined,
                    })
                  }
                >
                  {options.value?.types.map((type) => (
                    <option key={type}>{type}</option>
                  ))}
                </select>
              </label>
              <label>
                频率（Hz）
                <input
                  required
                  type="number"
                  min="0.001"
                  max={100000}
                  step="any"
                  disabled={busy}
                  value={stream.hz || ""}
                  onChange={(event) =>
                    change(i, { hz: Number(event.target.value) })
                  }
                />
              </label>
              <button
                type="button"
                disabled={busy || streams.length < 2}
                aria-label={"移除话题 " + (i + 1)}
                onClick={() => remove(i)}
              >
                移除
              </button>
              {options.value?.action_types?.includes(stream.message_type) && (
                <label className="receiver-action">
                  <input
                    type="checkbox"
                    checked={stream.action ?? false}
                    disabled={busy}
                    onChange={(event) =>
                      change(i, { action: event.target.checked })
                    }
                  />
                  将话题 {i + 1} 写为动作指令（action）
                </label>
              )}
            </div>
          ))}
          <p>
            通道名需唯一并保持固定，例如
            front、wrist、joints、target。勾选动作时按 DDS
            发布时间对齐，请同步设备时钟，确认指令对应当时的观测。发射器须与网关在同一
            DDS
            域且网络互通。请填写实际发布频率。各路收到消息后，封存时按频率对齐并生成
            LeRobot。每条录制上限 256 MiB、4096 片。
          </p>
          {error && <Feedback kind="error">{error}</Feedback>}
          <div className="modal-actions">
            <button type="button" disabled={busy} onClick={onClose}>
              取消
            </button>
            <button className="primary" disabled={busy} type="submit">
              {busy ? "正在提交…" : "启动接收"}
            </button>
          </div>
        </form>
      )}
    </Modal>
  );
}
