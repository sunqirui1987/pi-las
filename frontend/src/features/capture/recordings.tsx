/** 成员创建采集授权、监看实际回执、下载和登记原件。 */
import { KeyDialog } from "../api-keys/key-dialog";
import { KeyPicker } from "../api-keys/key-picker";
import { useState } from "react";
import { ReceiverDialog } from "./receiver-dialog";
import { DownloadButton } from "../shared/download-button";
import Link from "next/link";
import {
  recordingTime,
  recordingDuration,
} from "../../components/recording-time";
import { Terminal, Download, Radio, KeyRound, RefreshCw } from "lucide-react";
import {
  bindRecordingKey,
  recordingURL,
  type Recording,
} from "../../adapters/capture/captures";
import { CodeBlock } from "../../components/code-block";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Modal } from "../../components/modal";
import { Feedback } from "../../components/feedback";
import { useRecordings } from "./use-recordings";

const states = {
  WAITING: "等待设备",
  LAUNCHING: "正在启动",
  FAILED: "接收失败",
  STARTING: "等待接收器启动",
  STOPPING: "正在封存",
  RECEIVING: "接收中",
  SEALED: "已封存",
  ABORTED: "已放弃",
  EXPIRED: "已过期",
};

/** 将接收故障映射为可操作的排查提示，不向成员披露进程输出。 */
function failureMessage(reason?: string) {
  switch (reason) {
    case "EMPTY_TOPIC":
      return "至少一个话题没有消息，请检查发布器、域编号、话题类型和 DDS 网络。";
    case "SOURCE_CLOCK":
      return "DDS 发布时间无效或倒退，请同步发布设备与网关时钟后重新采集。";
    case "MESSAGE_GAP":
      return "DDS 发布序号不连续，请确认每个话题只有一个发布器，检查网络和接收负载后重新录制。";
    case "MESSAGE_SIZE":
      return "单条消息超出分片限制，请选择压缩图像话题。";
    case "SEAL_TIMEOUT":
      return "网关处理超时，请检查存储响应和编码负载后重新录制。";
    case "STORAGE_UNAVAILABLE":
      return "录制文件写入或回读失败，请检查结果存储和网络。";
    case "NO_ALLOWED_ROUTE":
      return "没有可用的录制存储路径，请联系管理员检查结果目录及授权。";
    case "PARTS_MISSING":
      return "录制清单与已接收的分片不完整，请检查连接后重新录制。";
    case "REJECTED":
      return "网关未能确认录制完整性。请用下方录制编号核对网关日志中的具体原因。";
    case "INTERRUPTED":
      return "订阅进程已中断，请重新录制。";
    default:
      return "订阅进程运行失败，请检查网关的 ROS 2 环境或 Docker 镜像。";
  }
}

/** 等待消息、订阅和封存过程都归入进行中，刷新时记录不会因收到首片而消失。 */
function groupLabel(row: Recording) {
  switch (row.state) {
    case "WAITING":
      return "待上传";
    case "RECEIVING":
      return row.managed ? "进行中" : "上传中";
    case "STARTING":
    case "LAUNCHING":
    case "STOPPING":
      return "进行中";
    case "SEALED":
      return "已封存";
    default:
      return "已终止";
  }
}

/** 已订阅但尚未落盘首片时，提示成员核对本地发射端。 */
function stateLabel(row: Recording) {
  if (row.dataset_id) {
    return "已登记";
  }
  if (!row.managed && (row.state === "WAITING" || row.state === "RECEIVING")) {
    return groupLabel(row);
  }
  if (row.managed && row.state === "RECEIVING" && !row.parts) {
    return "等待消息";
  }
  return states[row.state];
}

/** 只有服务端确认封存的原件可登记为共享数据集。 */
export function Recordings({
  ros,
  showCommands,
}: {
  ros: boolean;
  /** 定位到本机运行说明，只切换文档章节。 */
  showCommands: () => void;
}) {
  const {
    list,
    control,
    controlError,
    controlling,
    intent,
    name,
    keyID,
    selectKey,
    recordingID,
    error,
    busy,
    open,
    edit,
    submit,
    remove,
  } = useRecordings();
  const [binding, setBinding] = useState<Recording>();
  const [launching, setLaunching] = useState(false);
  const [filters, setFilters] = useState({ ros: "全部", api: "全部" });
  const mode = ros ? "ros" : "api";
  const active = filters[mode];
  /** 切换接入方式后保留各自的筛选条件。 */
  function setSelected(label: string) {
    setFilters((previous) => ({ ...previous, [mode]: label }));
  }
  const rows = list.value?.filter((row) => Boolean(row.managed) === ros);
  const groups = ros
    ? ["全部", "进行中", "已封存", "已终止"]
    : ["全部", "待上传", "上传中", "已封存", "已终止"];
  const visible = rows?.filter(
    (row) => active === "全部" || groupLabel(row) === active,
  );
  const titleText = ros ? "我的 ROS 2 采集" : "我的 API 采集";
  const creating = intent?.kind === "create";
  let title = "登记数据集";
  let description =
    "登记后，工作台成员可以预览、下载这份数据集，并在工作流中选择它。";
  let confirm = "确认登记";
  if (creating) {
    title = "新建上传录制";
    description =
      "用所选 API Key 上传，录制窗口为 24 小时。每条上限 4096 片、256 MiB。";
    confirm = "创建录制";
  }
  return (
    <>
      {ros ? (
        <div className="card capture-paths">
          <section className="capture-path">
            <h2>
              <Radio size={18} aria-hidden />1 · 在网关接收
            </h2>
            <p>
              填写设备、录制时长和订阅话题。使用本地示例时，保留默认的关节和图像话题。
            </p>
            <button
              className="primary icon-button"
              type="button"
              onClick={() => {
                setSelected("全部");
                setLaunching(true);
              }}
            >
              启动 ROS 2 接收器
            </button>
          </section>
          <section className="capture-path">
            <h2>
              <Terminal size={18} aria-hidden />2 · 在本机发射
            </h2>
            <p>
              在你的终端运行自己的 ROS 2
              节点，或按下方开发文档运行示例。停止录制后，发射器会继续运行。
            </p>
            <div className="capture-row">
              <a
                className="capture-link"
                href="/samples/ros_publisher.py"
                download
              >
                <Download size={15} aria-hidden /> 下载本地发射器
              </a>
              <a
                className="capture-link"
                href="#capture-docs"
                onClick={showCommands}
              >
                查看运行命令
              </a>
            </div>
          </section>
        </div>
      ) : (
        <section className="card capture-path">
          <h2>
            <KeyRound size={18} aria-hidden />
            通过 HTTP 上传录制
          </h2>
          <ol className="upload-steps">
            <li>
              <strong>创建录制</strong>
              <p>选择已有的工作台 API Key，24 小时内上传。</p>
            </li>
            <li>
              <strong>在设备端上传</strong>
              <p>
                设置环境变量并运行 Python 示例。
                <a href="/samples/upload_demonstration.py" download>
                  下载双机位示教示例
                </a>
              </p>
            </li>
            <li>
              <strong>登记数据集</strong>
              <p>在下方查看进度，封存后登记。</p>
            </li>
          </ol>
          <button
            className="primary icon-button"
            type="button"
            onClick={() => {
              setSelected("全部");
              open({ kind: "create" });
            }}
          >
            新建上传录制
          </button>
        </section>
      )}
      <section className="card capture-recordings" aria-label={titleText}>
        <div className="capture-row">
          <h2>{titleText}</h2>
          {rows && <span className="capture-count">{rows.length}</span>}
          <div
            className="capture-options record-filters"
            role="group"
            aria-label="采集分类"
          >
            {groups.map((label) => (
              <button
                key={label}
                type="button"
                aria-pressed={active === label}
                onClick={() => setSelected(label)}
              >
                {label}
              </button>
            ))}
          </div>
          <button
            className="icon-button"
            type="button"
            aria-label="刷新采集记录"
            onClick={list.refresh}
          >
            <RefreshCw size={15} aria-hidden />
          </button>
        </div>
        {launching && (
          <ReceiverDialog
            onClose={() => setLaunching(false)}
            onStarted={() => {
              setLaunching(false);
              list.refresh();
            }}
          />
        )}
        {controlError && <Feedback kind="error">{controlError}</Feedback>}
        {list.loading && <Feedback kind="loading">正在读取采集记录…</Feedback>}
        {list.error && (
          <Feedback
            kind="error"
            action={<button onClick={list.retry}>重试</button>}
          >
            {list.error}
          </Feedback>
        )}
        {visible?.length === 0 && (
          <div className="capture-empty">
            {active !== "全部" ? (
              <>
                <p>暂无「{active}」记录</p>
                <button type="button" onClick={() => setSelected("全部")}>
                  查看全部
                </button>
              </>
            ) : (
              <p>
                {ros
                  ? "暂无 ROS 2 录制。启动接收器后，进度会显示在这里。"
                  : "暂无 API 录制。创建录制后，在这里查看设备上传进度。"}
              </p>
            )}
          </div>
        )}
        {binding && (
          <KeyDialog
            upload
            id={binding.id}
            current={binding.api_key_id}
            bind={bindRecordingKey}
            close={() => setBinding(undefined)}
            refresh={() => {
              setBinding(undefined);
              list.refresh();
            }}
          />
        )}
        {visible?.map((row) => (
          <div className="capture-recording" key={row.id}>
            <div>
              <div className="record-name">
                <strong>{row.name}</strong>
                {row.format === "LEROBOT_V3" && (
                  <span className="pill">LeRobot</span>
                )}
              </div>
              <p>
                {row.device ||
                  (row.state === "WAITING" ? "等待设备上报" : "未提供设备")}
                {row.recorded_at && " · " + recordingTime(row.recorded_at)}
              </p>
              {!ros && (
                <p className="muted">
                  录制编号 <code>{row.id}</code>
                  {row.api_key_id && " · Key " + row.api_key_id.slice(-8)}
                </p>
              )}
              {ros && row.topics?.length ? (
                <details className="receiver-topics">
                  <summary>订阅话题（{row.topics.length}）</summary>
                  {row.task && <p>任务指令 · {row.task}</p>}
                  {row.topics.map((topic) => (
                    <p key={topic.topic}>
                      {topic.key} · <code>{topic.topic}</code> ·{" "}
                      {topic.message_type} · {topic.hz} Hz{" "}
                      {topic.action && " · 动作指令"}
                    </p>
                  ))}
                </details>
              ) : null}
              {row.state === "FAILED" && (
                <div className="capture-failure">
                  <p>{row.failure_detail || failureMessage(row.failure)}</p>
                  {ros && (
                    <p>
                      录制编号 <code>{row.id}</code>
                    </p>
                  )}
                </div>
              )}
            </div>
            <div className="record-size">
              <span>
                {row.parts} 片 · {(row.bytes / 1024).toFixed(1)} KiB
              </span>
              {row.duration_ns && <p>{recordingDuration(row.duration_ns)}</p>}
            </div>
            <span className="pill" data-state={row.state}>
              {stateLabel(row)}
            </span>
            <div className="capture-row">
              {!row.managed && ["WAITING", "RECEIVING"].includes(row.state) && (
                <button onClick={() => setBinding(row)}>
                  {row.api_key_id ? "更换 API Key" : "关联 API Key"}
                </button>
              )}
              {row.managed && row.state === "RECEIVING" && (
                <button
                  type="button"
                  disabled={Boolean(controlling)}
                  onClick={() => void control(row.id, "stop")}
                >
                  停止接收并封存
                </button>
              )}
              {row.state === "SEALED" && !row.dataset_id && (
                <button
                  type="button"
                  className="capture-register"
                  aria-haspopup="dialog"
                  onClick={() => open({ kind: "register", row })}
                >
                  登记数据集
                </button>
              )}
              {row.dataset_id && (
                <Link
                  className="capture-link capture-register"
                  href={"/datasets/" + encodeURIComponent(row.dataset_id)}
                >
                  查看数据集
                </Link>
              )}
              {row.state === "SEALED" && (
                <DownloadButton
                  className="capture-link"

                  path={recordingURL(row.id)}
                >
                  {row.format === "LEROBOT_V3" ? "下载 LeRobot" : "下载原件"}
                </DownloadButton>
              )}
              {!row.dataset_id && (
                <button
                  type="button"
                  onClick={() => open({ kind: "delete", row })}
                >
                  删除
                </button>
              )}
            </div>
          </div>
        ))}
        {intent?.kind === "delete" && (
          <ConfirmDialog
            title="删除采集记录"
            description={
              "确定撤销「" +
              intent.row.name +
              "」的设备授权并永久删除其原件？已被共享数据集引用的原件不能删除。"
            }
            label="确认删除"
            onClose={() => open()}
            onConfirm={remove}
          />
        )}
        {intent && intent.kind !== "delete" && (
          <Modal
            title={recordingID ? "录制已创建" : title}
            busy={busy}
            onClose={() => open()}
            description={description}
          >
            {recordingID ? (
              <>
                <p>
                  将下方录制编号设为 PILAS_RECORDING_ID，将关联的 API Key
                  通过密钥管理工具注入 PILAS_API_KEY。
                </p>
                <CodeBlock
                  language="PILAS_RECORDING_ID"
                  label="复制录制编号"
                  code={recordingID}
                />
                <div className="modal-actions">
                  <button className="primary" onClick={() => open()}>
                    知道了
                  </button>
                </div>
              </>
            ) : (
              <form
                className="modal-form"
                onSubmit={(event) => {
                  event.preventDefault();
                  void submit();
                }}
              >
                <label>
                  {creating ? "采集名称" : "数据集名称"}
                  <input
                    required
                    data-initial-focus
                    disabled={busy}
                    maxLength={creating ? 80 : 120}
                    value={name}
                    onChange={(event) => edit(event.target.value)}
                    placeholder="例如：装配台 03 · 抓取测试"
                  />
                </label>
                {creating && (
                  <KeyPicker
                    value={keyID}
                    onChange={selectKey}
                    disabled={busy}
                  />
                )}
                {error && <Feedback kind="error">{error}</Feedback>}
                <div className="modal-actions">
                  <button type="button" disabled={busy} onClick={() => open()}>
                    取消
                  </button>
                  <button
                    className="primary"
                    type="submit"
                    disabled={busy || !name.trim() || (creating && !keyID)}
                  >
                    {confirm}
                  </button>
                </div>
              </form>
            )}
          </Modal>
        )}
      </section>
    </>
  );
}
