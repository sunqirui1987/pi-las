"use client";

/** 工作台成员选取共享录制，在本页预检和发布个人训练数据。 */
import { useSearchParams, useRouter } from "next/navigation";
import Link from "next/link";
import {
  ArrowLeft,
  ArrowRight,
  BookOpen,
  Check,
  ChevronLeft,
  ChevronRight,
  Settings2,
  Database,
  History,
  X,
} from "lucide-react";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { recordingDuration } from "../../components/recording-time";
import { type Template } from "../../adapters/training-api/training";
import { useCatalog } from "../datasets/use-catalog";
import { useTraining } from "./use-training";
import { TrainingDocs, ReleasePage } from "./training-docs";
import { TrainingHistory } from "./training-history";
import { templates, releaseURL, splitCounts } from "./training-examples";
import { QualityReport, Profile } from "./training-report";
import { SelectionDialog } from "./selection-dialog";
import "./training.css";

const hints = {
  pi07: "整理图像、指令、状态和动作，供自有训练器使用。",
  lingbot: "映射 SO-101 双机位、机械臂和夹爪，按需读取。",
  python: "用 SDK 读取帧或动作窗口，可接 PyTorch 和其他 VLA。",
};

const steps = ["选择数据", "配置训练", "确认发布"];

/** 只展示当前进度，返回修改会清除后续确认。 */
function Progress({ current }: { current: number }) {
  return (
    <ol className="training-steps" aria-label="发布进度">
      {steps.map((label, i) => (
        <li
          key={label}
          aria-current={current === i ? "step" : undefined}
          data-done={i < current}
        >
          <span>{i < current ? <Check size={15} /> : i + 1}</span>
          {label}
        </li>
      ))}
    </ol>
  );
}

/** 仅在配置时显示模型选择。每个模板明确交付内容与适用条件。 */
function Templates({
  value,
  choose,
}: {
  value: Template;
  /** 切换模板时废弃旧预检和确认。 */
  choose: (template: Template) => void;
}) {
  return (
    <div
      className="training-templates"
      role="radiogroup"
      aria-label="模型接入模板"
    >
      {Object.entries(templates).map(([key, label]) => {
        const template = key as Template;
        return (
          <label key={key} data-selected={value === key}>
            <input
              type="radio"
              name="template"
              checked={value === key}
              onChange={() => choose(template)}
            />
            <strong>{label}</strong>
            <span>{hints[template]}</span>
          </label>
        );
      })}
    </div>
  );
}

/** 选择和配置跨步骤保留，记录与指南独立查看，不覆盖未提交的选择。 */
export function TrainingGuide({ initial = "" }: { initial?: string }) {
  const params = useSearchParams();
  const release = params.get("release");
  if (release) {
    return <ReleasePage key={release} id={release} />;
  }
  return <Publisher initial={initial} view={params.get("view")} />;
}

/** 只在发布工作区持有草稿，独立调用页无需查询源数据集目录。 */
function Publisher({
  initial,
  view,
}: {
  initial: string;
  view: string | null;
}) {
  const router = useRouter();
  const catalog = useCatalog("ready");
  const state = useTraining(initial);
  const { selection, preview } = state;

  /** 保留从数据集详情带入的选择，进入版本页后使用独立的发布编号。 */
  function navigate(page: string) {
    const query = new URLSearchParams();
    if (initial) {
      query.set("dataset", initial);
    }
    if (page) {
      query.set("view", page);
    }
    router.push("/training-api" + (query.size ? "?" + query.toString() : ""));
  }

  /** 发布成功后进入独立版本页，刷新时使用同一编号。 */
  async function publish() {
    const plan = await state.save();
    if (plan?.plan_id) {
      router.replace(releaseURL(plan.plan_id));
    }
  }

  if (view === "history" || view === "guide") {
    return (
      <div className="training-page">
        <PageHeading
          title={view === "history" ? "发布记录" : "模型接入指南"}
          description={
            view === "history"
              ? "查看最近 20 个发布版本，选择一个版本在训练机上调用。"
              : "选择目标模型，了解数据要求和训练器接法。"
          }
          action={
            <div className="training-tools">
              <button onClick={() => navigate("")}>
                <ArrowLeft size={16} />
                返回发布
              </button>
              {view === "history" ? (
                <button onClick={() => navigate("guide")}>
                  <BookOpen size={16} />
                  接入指南
                </button>
              ) : (
                <button onClick={() => navigate("history")}>
                  <History size={16} />
                  发布记录
                </button>
              )}
            </div>
          }
        />
        {view === "history" ? (
          <TrainingHistory />
        ) : (
          <TrainingDocs
            template={state.configuring ? selection.template : undefined}
            choose={(template) => {
              state.change({ template });
              navigate("");
            }}
          />
        )}
      </div>
    );
  }
  if (state.published) {
    return (
      <div className="training-page">
        <Feedback kind="loading">发布成功，正在打开调用示例…</Feedback>
      </div>
    );
  }
  const counts = preview && splitCounts(preview);
  const ids = selection.dataset_ids;
  const rows = catalog.value?.items;
  const valid =
    Number.isInteger(selection.horizon) &&
    selection.horizon >= 1 &&
    selection.horizon <= 256;
  let step = 0;
  if (state.configuring) {
    step = 1;
  }
  if (preview) {
    step = 2;
  }

  return (
    <div className="training-page">
      <PageHeading
        title="发布训练数据"
        description="发布固定版本，在训练机上用 Python SDK 按需读取。"
        action={
          <div className="training-tools">
            <button disabled={state.busy} onClick={() => navigate("history")}>
              <History size={16} />
              发布记录
            </button>
            <button disabled={state.busy} onClick={() => navigate("guide")}>
              <BookOpen size={16} />
              接入指南
            </button>
          </div>
        }
      />
      {state.conflict && (
        <SelectionDialog
          plan={state.conflict}
          cancel={state.cancelResolution}
          resolve={state.resolve}
        />
      )}
      <Progress current={step} />
      {step === 0 && (
        <CollectionPanel
          title="选择数据集"
          icon={Database}
          filters={
            <SearchField
              label="搜索训练数据集"
              placeholder="按数据集名称搜索"
              value={catalog.query}
              onChange={(text) => catalog.filter(text, "ready")}
            />
          }
        >
          {catalog.loading && (
            <Feedback kind="loading">正在读取就绪数据集…</Feedback>
          )}
          {catalog.error && (
            <Feedback
              kind="error"
              action={<button onClick={catalog.retry}>重试</button>}
            >
              {catalog.error}
            </Feedback>
          )}
          {rows?.length === 0 && (
            <EmptyState
              icon={Database}
              title={catalog.query ? "没有匹配的数据集" : "暂无就绪数据集"}
              description="录制转换完成或工作流发布后即可选择。"
              action={
                catalog.query ? (
                  <button onClick={() => catalog.filter("", "ready")}>
                    清空搜索
                  </button>
                ) : (
                  <Link href="/datasets">前往数据集</Link>
                )
              }
            />
          )}
          {rows && rows.length > 0 && (
            <div className="table-scroll">
              <table className="collection-table">
                <thead>
                  <tr>
                    <th>数据集</th>
                    <th>类型</th>
                    <th>示范数</th>
                    <th>时长</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((item) => {
                    const id = item.dataset_id;
                    const selected = ids.includes(id);
                    const title = item.display_name || item.name;
                    return (
                      <tr key={id} data-selected={selected}>
                        <td>
                          <label className="training-check">
                            <input
                              type="checkbox"
                              checked={selected}
                              disabled={
                                state.busy || (!selected && ids.length >= 64)
                              }
                              onChange={() => state.toggle(id, item)}
                            />
                            <span>{title}</span>
                          </label>
                        </td>
                        <td>{item.is_result ? "结果版本" : "原始录制"}</td>
                        <td>{item.episodes ?? "—"}</td>
                        <td>
                          {recordingDuration(item.duration_ns ?? undefined) ||
                            "—"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}

          {initial && ids.includes(initial) && state.initialError && (
            <Feedback kind="error">{state.initialError}</Feedback>
          )}
          <div className="training-foot">
            <span className="muted" aria-live="polite">
              已选 {ids.length} / 64
            </span>
            <div className="training-pager">
              <button
                aria-label="上一页"
                disabled={catalog.page === 1}
                onClick={catalog.previous}
              >
                <ChevronLeft size={15} />
              </button>
              <span>{catalog.page}</span>
              <button
                aria-label="下一页"
                disabled={!catalog.more}
                onClick={catalog.next}
              >
                <ChevronRight size={15} />
              </button>
            </div>
            <button
              className="primary"
              disabled={!ids.length || ids.length > 64}
              onClick={() => state.setConfiguring(true)}
            >
              下一步 <ArrowRight size={16} />
            </button>
          </div>
        </CollectionPanel>
      )}
      {step === 1 && (
        <section className="card training-panel">
          <div className="training-heading">
            <h2>选择训练方式</h2>
            <details className="training-selection">
              <summary>已选 {ids.length} 个数据集</summary>
              {ids.map((id, i) => (
                <div key={id} className="training-choice">
                  <small>set-{String(i + 1).padStart(2, "0")}</small>
                  <Link href={"/datasets/" + encodeURIComponent(id)}>
                    {state.name(id)}
                  </Link>
                  <button
                    aria-label={"移除 " + state.name(id)}
                    disabled={state.busy}
                    onClick={() => {
                      state.toggle(id);
                      if (ids.length === 1) {
                        state.back();
                      }
                    }}
                  >
                    <X size={14} />
                  </button>
                </div>
              ))}
            </details>
          </div>
          <fieldset disabled={state.busy}>
            <label className="training-name">
              训练数据集名称
              <input
                value={selection.name}
                maxLength={80}
                placeholder="留空时按所选数据集自动命名"
                onChange={(event) => state.change({ name: event.target.value })}
              />
            </label>
            <Templates
              value={selection.template}
              choose={(template) => state.change({ template })}
            />
            {selection.template === "lingbot" && (
              <p className="muted">
                适合前置和腕部相机、六轴绝对位置控制。发布后提供字段映射和可选的目录转换脚本。
              </p>
            )}
            {selection.template === "pi07" && (
              <p className="muted">
                提供可运行的数据准备示例。π0.7
                的训练器和权重需自行提供，尚未验证官方微调流程。
              </p>
            )}
            {selection.template === "python" && (
              <p className="muted">
                不确定选哪种时可先试读。没有控制动作的录制也可以查看图像和指令。
              </p>
            )}
            <details className="training-settings">
              <summary>
                <Settings2 size={16} />
                划分与动作窗口{" "}
                <span>
                  {selection.validation_percent}% 验证 ·{" "}
                  {selection.horizon || "—"} 步
                </span>
              </summary>
              <div className="training-fields">
                <label>
                  动作步数
                  <input
                    type="number"
                    min="1"
                    max="256"
                    value={selection.horizon || ""}
                    onChange={(event) =>
                      state.change({ horizon: Number(event.target.value) })
                    }
                  />
                </label>
                <label>
                  验证比例
                  <select
                    value={selection.validation_percent}
                    onChange={(event) =>
                      state.change({
                        validation_percent: Number(event.target.value),
                      })
                    }
                  >
                    {[0, 10, 20, 25, 30, 50].map((n) => (
                      <option key={n} value={n}>
                        {n}%
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              <p className="muted">
                动作步数决定每个样本包含多少步连续动作。去重后，每个来源从末尾留出完整示范用于验证，只有一条时全部用于训练。
              </p>
            </details>
          </fieldset>
          {!valid && (
            <Feedback kind="error">
              请输入 1 至 256 之间的整数动作步数。
            </Feedback>
          )}
          {state.error && <Feedback kind="error">{state.error}</Feedback>}
          <div className="training-foot">
            <button disabled={state.busy} onClick={state.back}>
              上一步
            </button>
            <button
              className="primary"
              disabled={!valid || state.busy || !ids.length}
              onClick={() => void state.inspect()}
            >
              {state.busy ? "正在检查…" : "预检所选数据"}
              <ArrowRight size={16} />
            </button>
          </div>
        </section>
      )}
      {step === 2 && preview && (
        <section className="card training-panel">
          <h2>{preview.issues.length ? "请先解决以下问题" : "核对训练数据"}</h2>
          <div className="training-summary">
            <span>
              接入方式<strong>{templates[preview.template]}</strong>
            </span>
            <span>
              训练示范
              <strong>{counts?.train} 条</strong>
            </span>
            <span>
              验证示范
              <strong>{counts?.validation} 条</strong>
            </span>
            <span>
              动作窗口<strong>{preview.horizon} 步</strong>
            </span>
          </div>
          {!preview.issues.length && preview.template !== "python" && (
            <p className="muted">
              已检查机位、关节字段和帧率的一致性。每个样本含{" "}
              {preview.sources[0].profile.cameras.length} 路图像、任务指令和{" "}
              {preview.sources[0].profile.state?.length} 维状态，学习接下来的{" "}
              {preview.horizon} 步动作。
            </p>
          )}
          <QualityReport plan={preview} />
          <details className="training-settings">
            <summary>查看各来源的机位、关节和划分</summary>
            <Profile plan={preview} />
          </details>
          {preview.issues.map((issue) => (
            <Feedback kind="error" key={issue}>
              {issue}
            </Feedback>
          ))}
          {!preview.issues.length && (
            <>
              <p className="muted">
                系统已按整条录制划分数据。同一条示范只会进入一组，验证集用于检查模型在未参与训练的示范上的表现。
              </p>
              <p className="muted">
                发布后会生成固定版本和专属 SDK
                调用代码。只有你能查看发布记录，训练由你在训练机上启动。
              </p>
            </>
          )}
          {state.error && <Feedback kind="error">{state.error}</Feedback>}
          <div className="training-foot">
            <button disabled={state.busy} onClick={state.back}>
              返回配置
            </button>
            {!preview.issues.length && (
              <button
                className="primary"
                disabled={state.busy}
                onClick={() => void publish()}
              >
                {state.busy ? "正在发布…" : "固化并发布"}
              </button>
            )}
          </div>
        </section>
      )}
    </div>
  );
}
