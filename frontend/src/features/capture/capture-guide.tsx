"use client";

/** 成员查阅协议和映射的入口。所有示例在本地切换，设备端凭证由环境变量注入。 */
import { Cable, Network, BookOpen, ArrowDown } from "lucide-react";
import { useState } from "react";
import { CodeBlock } from "../../components/code-block";
import { PageHeading } from "../../components/page-heading";
import {
  captureEndpoint,
  uploadExample,
  captureExample,
  formats,
  operations,
  type Operation,
} from "./examples";
import { RosGuide, type RosSection } from "./ros-guide";
import { Recordings } from "./recordings";

const modes = [
  { label: "ROS 2", icon: Network },
  { label: "API 上传", icon: Cable },
] as const;

/** 先选择采集方式，开发者可按需展开协议细节。 */
export function CaptureGuide() {
  const [mode, setMode] = useState<(typeof modes)[number]["label"]>("ROS 2");
  const [rosSection, setRosSection] = useState<RosSection>("快速接入");
  const ros = mode === "ROS 2";
  return (
    <>
      <PageHeading
        title="数据采集"
        description="通过 ROS 2 订阅或设备 API 采集，封存时自动生成 LeRobot 数据集。"
      />
      <div className="capture-guide">
        <div role="group" aria-label="接入方式" className="capture-modes">
          {modes.map(({ label, icon: Icon }) => (
            <button
              type="button"
              key={label}
              aria-pressed={mode === label}
              onClick={() => setMode(label)}
            >
              <Icon size={16} aria-hidden />
              {label}
            </button>
          ))}
          <a className="doc-jump" href="#capture-docs">
            <BookOpen size={15} aria-hidden />
            {ros ? "ROS 2 开发文档" : "API 开发文档"}
            <ArrowDown size={14} aria-hidden />
          </a>
        </div>
        <Recordings ros={ros} showCommands={() => setRosSection("快速接入")} />
        <section
          id="capture-docs"
          className="capture-docs"
          aria-labelledby="doc-title"
        >
          <h2 id="doc-title">
            <BookOpen size={18} aria-hidden />
            {ros ? "ROS 2 开发文档" : "API 开发文档"}
          </h2>
          {ros ? (
            <RosGuide section={rosSection} setSection={setRosSection} />
          ) : (
            <UploadGuide />
          )}
        </section>
      </div>
    </>
  );
}

const uploadSections = ["快速接入", "接口参考", "重试与封存"] as const;

/** 设备端代码和操作协议在同一页中切换。 */
function UploadGuide() {
  const [section, setSection] =
    useState<(typeof uploadSections)[number]>("快速接入");
  return (
    <section
      className="card capture-doc-content"
      aria-label="HTTP 上传开发示例"
    >
      <div
        role="group"
        aria-label="API 文档章节"
        className="capture-options doc-tabs"
      >
        {uploadSections.map((label) => (
          <button
            key={label}
            type="button"
            aria-pressed={section === label}
            onClick={() => setSection(label)}
          >
            {label}
          </button>
        ))}
        <span className="api-route">
          <span className="capture-method">POST</span>
          <code>{captureEndpoint}</code>
        </span>
      </div>
      {section === "快速接入" && (
        <div className="capture-columns capture-quickstart">
          <div className="capture-instructions">
            <h3>用 Python 上传一条录制</h3>
            <ol className="doc-steps">
              <li>
                <strong>新建上传录制</strong>
                <p>
                  在{" "}
                  <a href="/api-keys" target="_blank" rel="noopener noreferrer">
                    API Keys
                  </a>{" "}
                  创建 Key。新建录制时选择这把 Key，设备端设置 PILAS_API_KEY
                  和录制编号 PILAS_RECORDING_ID。
                </p>
              </li>
              <li>
                <strong>复制并运行示例</strong>
                <p>
                  保存为 upload.py，执行 python3
                  upload.py。示例使用当前工作台地址，远程设备请换成可访问的
                  HTTPS 地址。
                </p>
              </li>
              <li>
                <strong>确认返回 SEALED</strong>
                <p>
                  示例会依次声明通道、上传两条测力数据并封存。在「我的 API
                  采集」中选择登记数据集。
                </p>
              </li>
            </ol>
          </div>
          <CodeBlock
            language="Python 3 · 标准库"
            label="复制上传示例"
            code={uploadExample(window.location.origin)}
          />
        </div>
      )}
      {section === "接口参考" && (
        <>
          <div className="capture-auth">
            <code>Authorization: Bearer &lt;工作台 API Key&gt;</code>
            <code>Content-Type: application/json</code>
            <p>
              除 status 外，每次写入都要携带
              Idempotency-Key。同一操作重试沿用原键。
            </p>
          </div>
          <DeviceProtocol />
        </>
      )}
      {section === "重试与封存" && <RecoveryGuide />}
    </section>
  );
}

/** 按操作关联字段、回执和复制内容，切换示例时清除旧复制状态。 */
function DeviceProtocol() {
  const [op, setOp] = useState<Operation>("begin");
  const [format, setFormat] = useState<(typeof formats)[number]>("请求示例");
  const current = operations[op];
  const example = captureExample(op, format);
  return (
    <section className="card capture-panel" aria-label="设备请求">
      <div role="group" aria-label="采集操作" className="capture-operations">
        {(Object.keys(operations) as Operation[]).map((name) => (
          <button
            type="button"
            key={name}
            aria-pressed={name === op}
            onClick={() => setOp(name)}
          >
            <code>{name}</code>
            {operations[name].title}
          </button>
        ))}
      </div>
      <div className="capture-columns">
        <div className="capture-instructions">
          <h2>{current.title}</h2>
          <p>{current.detail}</p>
          <dl>
            {current.fields.map(([field, meaning]) => (
              <div key={field}>
                <dt>
                  <code>{field}</code>
                </dt>
                <dd>{meaning}</dd>
              </div>
            ))}
          </dl>
          <p className="capture-note">{current.note}</p>
        </div>
        <div>
          <div role="group" aria-label="示例类型" className="capture-options">
            {formats.map((name) => (
              <button
                type="button"
                key={name}
                aria-pressed={format === name}
                onClick={() => setFormat(name)}
              >
                {name}
              </button>
            ))}
          </div>
          <CodeBlock key={op + format} {...example} label={"复制" + format} />
          {format === "cURL" && (
            <p className="capture-tip">
              设置 PILAS_BASE_URL、PILAS_RECORDING_ID 和
              PILAS_API_KEY。请使用与录制关联的工作台 Key。
            </p>
          )}
        </div>
      </div>
    </section>
  );
}

/** 设备上传的恢复约束与正式登记条件。 */
function RecoveryGuide() {
  return (
    <div className="capture-help">
      <p>
        单次请求最多 16 MiB，分片原文最多 8 MiB、10 万行。每条最多 4096 片、256
        MiB。按通道保存原始报文，收到确认后再清理本地缓存。
      </p>
      <details open>
        <summary>重试与断点续传</summary>
        <p>
          除 status 外，每次写请求都需提供 Idempotency-Key。24
          小时内原键原内容返回原回执，同键不同内容返回 409。片号从 0
          开始，各通道分别编号。
        </p>
        <p>
          超时先查 status，对照本地原件补齐缺片。429 或 503 按 Retry-After
          退避。401 或 403 停止上传并检查批次授权。409 仅在 PARTS_MISSING
          时自动补传。
        </p>
      </details>
      <details open>
        <summary>生成并登记 LeRobot</summary>
        <p>
          每次采集生成一个 Episode。按声明顺序合并数值通道，控制指令需明确指定{" "}
          <code>kind: "action"</code>，其他数值写入{" "}
          <code>observation.state</code>。相机生成 MP4。封存成功后可下载 ZIP
          或登记到工作台。云目录仍按原格式登记。
        </p>
      </details>
    </div>
  );
}
