/** 发布成功和历史详情复用相同的训练机授权和按需读取示例。 */
import { KeyDialog } from "../api-keys/key-dialog";
import { useState } from "react";
import { useRouter } from "next/navigation";
import {
  ArrowLeft,
  ArrowRight,
  KeyRound,
  Package,
  Plus,
  CircleCheck,
  Database,
} from "lucide-react";
import { PageHeading } from "../../components/page-heading";
import { ExportIssues, Profile, QualityReport } from "./training-report";
import {
  models,
  templates,
  releaseURL,
  splitCounts,
  remoteExample,
  localExample,
} from "./training-examples";
import {
  bindKey,
  sdkURL,
  sdkVersion,
  type Plan,
  type Template,
} from "../../adapters/training-api/training";
import { CodeBlock } from "../../components/code-block";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { recordingTime } from "../../components/recording-time";
import { useRelease, useReleaseKey, useTrainingHistory } from "./use-training";

/** 安装只需执行一次。仅在打开说明时读取浏览器原点，预渲染不依赖 window。 */
function InstallSDK() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button onClick={() => setOpen(true)}>
        <Package size={16} />
        安装 SDK
      </button>
      {open && (
        <Modal
          title="安装 Python SDK"
          wide
          onClose={() => setOpen(false)}
          description={`在运行示例的 Python 3.10 或更高版本环境中安装或升级到 SDK ${sdkVersion}。`}
        >
          <div className="training-reader">
            <CodeBlock
              language="Shell"
              label="复制安装命令"
              code={
                'export PILAS_BASE_URL="' +
                window.location.origin +
                '"\npython3 -m pip install --upgrade "pilas-dataset[video] @ ${PILAS_BASE_URL}' +
                sdkURL +
                '"\npython3 -m pip show pilas-dataset'
              }
            />
            <p className="muted">
              确认版本为 {sdkVersion}。升级后请退出并重新打开 Python，或重启
              Notebook 内核。旧版不支持 api_key 参数。
            </p>
            <p className="muted">
              远程训练请把 PILAS_BASE_URL 换成训练机可访问的工作台 HTTPS
              根地址，并在同一终端运行示例。
            </p>
            <a href={sdkURL} download>
              单独下载 Python SDK
            </a>
          </div>
        </Modal>
      )}
    </>
  );
}

/** 按训练器展示字段含义，所有键名与已发布的 SDK 示例保持一致。 */
function FieldMap({ template }: { template: Template }) {
  return (
    <dl className="model-fields">
      {models[template].fields.map(([label, key, meaning]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>
            <code>{key}</code>
          </dd>
          <dd>{meaning}</dd>
        </div>
      ))}
    </dl>
  );
}

/** 直接从清单获取真实模型和划分，版本详情与接入代码互斥显示。 */
function ModelReader({
  plan,
  id,
  refresh,
}: {
  plan: Plan;
  id: string;
  /** 更新当前发布及关联信息。 */
  refresh: () => void;
}) {
  const [issuing, setIssuing] = useState(false);
  const [panel, setPanel] = useState("sample");
  const [useSubtasks, setUseSubtasks] = useState(false);
  const hasSubtasks = plan.quality.subtask_frames > 0;
  const key = useReleaseKey(plan.api_key_id);
  const [useEnvironment, setUseEnvironment] = useState(false);
  const secret = useEnvironment ? undefined : key.secret;
  const model = models[plan.template];
  const counts = splitCounts(plan);
  const { state, action, total } = plan.quality;
  const canBatch = total > 0 && state === total && action === total;
  const local = ["localhost", "127.0.0.1", "[::1]"].includes(
    window.location.hostname,
  );
  const label = templates[plan.template];
  const batch = panel === "batch";
  return (
    <section className="card release-card">
      <header className="release-header">
        <div className="release-intro">
          <div>
            <span className="model-label">{label}</span>
            <small role="status">
              <CircleCheck size={14} />
              训练数据已发布
            </small>
          </div>
          <h2>{plan.name}</h2>
          <p className="muted">
            版本 {plan.revision.slice(0, 12)}　·　训练 {counts.train}{" "}
            条　·　验证 {counts.validation} 条　·　动作窗口 {plan.horizon} 步
          </p>
        </div>
        <div className="release-actions">
          <InstallSDK />
          <button className="primary" onClick={() => setIssuing(true)}>
            <KeyRound size={16} />
            {plan.api_key_id ? "更换 API Key" : "关联 API Key"}
          </button>
        </div>
      </header>
      {issuing && (
        <KeyDialog
          bind={bindKey}
          id={id}
          current={plan.api_key_id}
          close={() => setIssuing(false)}
          refresh={refresh}
        />
      )}
      <p className="release-key">
        <KeyRound size={15} aria-hidden />
        <span>
          {plan.api_key_id
            ? "已关联 " +
              (key.name || "API Key") +
              " · " +
              plan.api_key_id.slice(-8)
            : "尚未关联 API Key，训练机暂时无法读取此版本。"}
        </span>
        {key.secret && (
          <button
            type="button"
            onClick={() => setUseEnvironment(!useEnvironment)}
          >
            {useEnvironment ? "显示真实 Key" : "改用环境变量"}
          </button>
        )}
        <a href="/api-keys" target="_blank" rel="noopener noreferrer">
          管理 API Keys ↗
        </a>
      </p>
      <div className="release-tabs" role="group" aria-label="数据集接入内容">
        <button
          aria-pressed={panel === "sample"}
          onClick={() => setPanel("sample")}
        >
          调用示例
        </button>
        <button aria-pressed={batch} onClick={() => setPanel("batch")}>
          接入训练器
        </button>
        <button
          aria-pressed={panel === "details"}
          onClick={() => setPanel("details")}
        >
          版本详情
        </button>
      </div>
      <div className="release-body">
        {panel === "details" ? (
          <>
            <QualityReport plan={plan} />
            <h3>数据来源与划分</h3>
            <Profile plan={plan} />
          </>
        ) : (
          <>
            <h3>{batch ? label + " · 训练批次" : model.title}</h3>
            {batch && <p className="muted">{model.training}</p>}
            {key.loading && (
              <Feedback kind="loading">正在读取关联的 API Key…</Feedback>
            )}
            {key.error && (
              <Feedback
                kind="error"
                action={<button onClick={key.retry}>重试</button>}
              >
                {key.error}
              </Feedback>
            )}
            {secret && (
              <p className="muted">
                已填入关联的真实 Key。安装 SDK
                后可直接运行。分享或提交代码前请改用环境变量。
              </p>
            )}
            {!secret && plan.api_key_id && !key.loading && (
              <p className="muted">
                {key.state === "private" &&
                  "仅 Key 创建人或管理员可查看完整值。"}
                {(key.state === "missing" || key.state === "unavailable") &&
                  "无法显示原值，请到 API Keys 检查或更换关联。"}
                请在训练机设置环境变量 PILAS_API_KEY，再运行示例。
              </p>
            )}
            {local && !batch && (
              <p className="muted">
                远程训练时，将 PILAS_BASE_URL 设为工作台的 HTTPS 地址。
              </p>
            )}
            {batch && !canBatch ? (
              <p>
                这个版本缺少状态或控制动作。可以在「调用示例」读取画面和指令，动作训练需选择含真实动作的录制。
              </p>
            ) : (
              <>
                {batch && (
                  <p className="muted">
                    {plan.sources.some((source) => source.groups) &&
                      "这份发布包含多组数据，示例读取第 1 组。可按版本详情修改 group 参数。"}
                    需安装 PyTorch。将 loader
                    传给训练循环，用掩码排除填充步。示例只读取第一批。
                  </p>
                )}
                {batch && canBatch && hasSubtasks && (
                  <div className="training-settings">
                    <label>
                      <input
                        type="checkbox"
                        checked={useSubtasks}
                        onChange={(event) =>
                          setUseSubtasks(event.target.checked)
                        }
                      />
                      使用子任务指令
                    </label>
                    <p className="muted">
                      {plan.quality.subtask_frames.toLocaleString()}{" "}
                      帧有子任务。开启后将当前步骤追加到总任务，首条指令前只用总任务。指令持续到下一条或示范结束。短窗口按设置补齐，训练时须使用有效步掩码。
                    </p>
                  </div>
                )}
                {!key.loading && (
                  <CodeBlock
                    key={
                      panel +
                      (secret ? "-inline" : "-env") +
                      String(useSubtasks)
                    }
                    language={label + "  /  Python"}
                    label={batch ? "复制训练批次代码" : "复制数据集调用代码"}
                    code={remoteExample(
                      plan,
                      window.location.origin,
                      batch,
                      secret,
                      useSubtasks && hasSubtasks,
                    )}
                  />
                )}
              </>
            )}
            {batch && <FieldMap template={plan.template} />}
            <p className="muted">{model.boundary}</p>
            {!batch && (
              <button
                className="release-next"
                onClick={() => setPanel("batch")}
              >
                查看训练批次示例 <ArrowRight size={15} />
              </button>
            )}
            <ExportIssues plan={plan} />
            {canBatch &&
              plan.quality.camera === total &&
              !plan.sources.some((source) => source.export_issues?.length) && (
                <details className="training-settings">
                  <summary>导出 LeRobot V3 · π0.5 和其他 VLA</summary>
                  <p className="muted">
                    设置 PILAS_API_KEY 后在训练机执行。按本次发布划分生成 train
                    和可选的 validation
                    目录。不同结构按组分别导出和统计，统计只来自训练集。请预留本地空间。
                  </p>
                  <CodeBlock
                    language="Shell"
                    label="复制 LeRobot 导出命令"
                    code={
                      'python3 -m pilas_dataset --url "${PILAS_BASE_URL:-' +
                      window.location.origin +
                      '}" --plan ' +
                      id +
                      " --export-lerobot pilas-data"
                    }
                  />
                </details>
              )}
            {batch && (
              <details className="training-settings">
                <summary>获取{label}示例脚本</summary>
                <p className="muted">
                  脚本从 PILAS_API_KEY
                  读取凭证。只保存清单和示例到新目录，训练数据按需读取。SDK
                  默认缓存 4 GiB。多机可向 plan.windows 传入 rank 和
                  world_size。
                </p>
                <CodeBlock
                  language="Shell"
                  label="复制脚本命令"
                  code={
                    'export PILAS_BASE_URL="${PILAS_BASE_URL:-' +
                    window.location.origin +
                    '}"\npython3 -m pilas_dataset --url "$PILAS_BASE_URL" --plan ' +
                    id +
                    " --examples pilas-example\ncd pilas-example\npython3 " +
                    model.script
                  }
                />
                {plan.template === "lingbot" && (
                  <p className="muted">
                    如需完整本地目录，请预留磁盘并安装 pandas 和支持 libx264 的
                    PyAV，再运行 python3 lingbot.py --convert。
                  </p>
                )}
                {plan.template === "python" && canBatch && (
                  <p className="muted">
                    在上述目录运行 python3 pytorch.py
                    可用真实数据试跑一次线性层参数更新。
                  </p>
                )}
              </details>
            )}
          </>
        )}
      </div>
    </section>
  );
}

/** 直接访问已发布版本时，加载或权限错误不展示其他版本的代码。 */
export function ReleasePage({ id }: { id: string }) {
  const router = useRouter();
  const resource = useRelease(id);
  const plan = resource.value;
  return (
    <div className="training-page">
      <PageHeading
        title={plan?.version === 1 ? "版本详情" : "调用训练数据"}
        action={
          <div className="training-tools">
            <button onClick={() => router.push("/training-api?view=history")}>
              <ArrowLeft size={15} />
              发布记录
            </button>
            <button onClick={() => router.push("/training-api")}>
              <Plus size={15} />
              新建发布
            </button>
          </div>
        }
      />
      {resource.loading && (
        <Feedback kind="loading">正在读取发布版本…</Feedback>
      )}
      {resource.error && (
        <Feedback
          kind="error"
          action={<button onClick={resource.retry}>重试</button>}
        >
          {resource.error}
        </Feedback>
      )}
      {plan &&
        (plan.version === 2 &&
        plan.plan_id === id &&
        Object.hasOwn(models, plan.template) ? (
          <ModelReader key={id} plan={plan} id={id} refresh={resource.retry} />
        ) : (
          <section className="card training-panel">
            <h2>{plan.name || "历史发布"}</h2>
            <p className="muted">
              此版本没有可用的训练索引，无法通过 SDK
              调用。可以查看原始划分或新建发布。
            </p>
            <Profile plan={plan} />
          </section>
        ))}
    </div>
  );
}

/** 指南只列出匹配当前模型的真实版本。本地读取作为另一个独立选项。 */
export function TrainingDocs({
  template,
  choose,
}: {
  template?: Template;
  /** 无匹配版本时，沿用草稿并带入当前查看的模板。 */
  choose: (template: Template) => void;
}) {
  const router = useRouter();
  const history = useTrainingHistory();
  const [active, setActive] = useState(template);
  const [chosen, setChosen] = useState("");
  // 进入指南时沿用当前配置。没有草稿时优先展示最近一次可直接调用的模型。
  const latest = history.value?.find(
    (plan) =>
      plan.version === 2 &&
      plan.plan_id &&
      Object.hasOwn(models, plan.template),
  );
  const current = active ?? latest?.template ?? "pi07";
  const model = models[current];
  const matches = history.value?.filter(
    (p) => p.version === 2 && p.plan_id && p.template === current,
  );
  const selectedID = (
    matches?.find((p) => p.plan_id === chosen) || matches?.[0]
  )?.plan_id;
  return (
    <section className="card release-card">
      <div
        className="release-tabs model-options"
        role="group"
        aria-label="选择接入模型"
      >
        {Object.entries(templates).map(([value, label]) => (
          <button
            key={value}
            aria-pressed={current === value}
            onClick={() => setActive(value as Template)}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="release-body" key={current}>
        <h2>{model.title}</h2>
        <p className="muted">{model.inputs}</p>
        <p className="muted">
          在{" "}
          <a href="/api-keys" target="_blank" rel="noopener noreferrer">
            API Keys
          </a>{" "}
          创建工作台 Key，在对应版本的调用页关联后，即可通过 Python SDK
          按需读取。
        </p>
        {history.loading && (
          <Feedback kind="loading">正在查找匹配版本…</Feedback>
        )}
        {history.error && (
          <Feedback
            kind="error"
            action={<button onClick={history.retry}>重试</button>}
          >
            {history.error}
          </Feedback>
        )}
        {matches && (
          <div className="guide-picker">
            <Database size={17} />
            {selectedID ? (
              <>
                <label>
                  可调用版本
                  <select
                    aria-label="选择发布版本"
                    value={selectedID}
                    onChange={(e) => setChosen(e.target.value)}
                  >
                    {matches.map((p) => (
                      <option key={p.plan_id} value={p.plan_id}>
                        {p.name} · {p.revision.slice(0, 12)} ·{" "}
                        {recordingTime(p.created_at)}
                      </option>
                    ))}
                  </select>
                </label>
                <button
                  className="primary"
                  onClick={() => router.push(releaseURL(selectedID))}
                >
                  调用数据集 <ArrowRight size={15} />
                </button>
              </>
            ) : (
              <>
                <p>最近的发布中没有{templates[current]}版本。</p>
                <button onClick={() => choose(current)}>使用此模板发布</button>
              </>
            )}
          </div>
        )}
        <h3>模型输入</h3>
        <FieldMap template={current} />
        <p>{model.training}</p>
        <p className="muted">{model.boundary}</p>
        <details className="training-settings">
          <summary>已有本地 LeRobot V3 目录</summary>
          <p className="muted">
            安装 SDK 后，将 recording 替换为实际录制目录。完整的 PI-LAS
            导出目录可用 Dataset.open_export 读取。
          </p>
          <InstallSDK />
          <CodeBlock
            language={templates[current] + "  /  Python"}
            label="复制本地示例"
            code={localExample(current)}
          />
        </details>
      </div>
    </section>
  );
}
