/** 文件弹窗只展示结构校验与固定参数。选择和提交由目录负责。 */
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import type { ExportFile } from "../../adapters/workflows/transfer";
import type { ImportRow } from "./use-workflow-transfer";

/** 一次文件操作的可见状态和用户可执行的操作。 */
type TransferDialogState = {
  exportIDs?: string[];
  output?: ExportFile;
  importing: boolean;
  rows: ImportRow[];
  uncertain: boolean;
  count: number;
  valid: boolean;
  busy: boolean;
  error: string;
  /** 取消操作并释放本次文件内容。 */
  close: () => void;
  /** 重新读取选中工作流。 */
  prepareExport: (ids: string[]) => void;
  /** 保存已核对的文件。 */
  download: () => void;
  /** 调整指定画布的名称或勾选状态。 */
  edit: (
    number: number,
    change: Partial<Pick<ImportRow, "name" | "selected">>,
  ) => void;
  /** 创建勾选的画布副本。 */
  submit: () => void;
};

/** 导入与下载使用独立确认步骤，避免将尚未校验的文件写入工作台。 */
export function WorkflowTransferDialogs({
  transfer,
  selectFiles,
}: {
  transfer: TransferDialogState;
  /** 再次选择本地 JSON 文件。 */
  selectFiles: () => void;
}) {
  const { exportIDs, output } = transfer;
  return (
    <>
      {exportIDs && (
        <Modal
          title="导出工作流"
          busy={transfer.busy}
          onClose={transfer.close}
          description="下载已保存的画布和参数，不含数据集、运行历史或平台凭证。"
          footer={
            <>
              <button
                type="button"
                disabled={transfer.busy}
                onClick={transfer.close}
              >
                取消
              </button>
              {transfer.error ? (
                <button
                  type="button"
                  onClick={() => transfer.prepareExport(exportIDs)}
                >
                  重试
                </button>
              ) : (
                <button
                  className="primary"
                  type="button"
                  disabled={!output}
                  onClick={transfer.download}
                >
                  下载 JSON
                </button>
              )}
            </>
          }
        >
          {transfer.busy && (
            <Feedback kind="loading">正在读取已保存的工作流…</Feedback>
          )}
          {transfer.error && <Feedback kind="error">{transfer.error}</Feedback>}
          {output && (
            <>
              <strong>{output.names.length} 条工作流</strong>
              <p>{output.names.join("、")}</p>
              {output.values.length > 0 && (
                <>
                  <p>以下固定值将以明文写入文件，请检查是否包含敏感信息。</p>
                  <div className="workflow-file-rows">
                    {output.values.map((field, i) => (
                      <div key={i}>
                        <small>
                          {field.workflow} · {field.node} ·{" "}
                          {field.target || "根字段"}
                        </small>
                        <pre>{field.value}</pre>
                      </div>
                    ))}
                  </div>
                </>
              )}
            </>
          )}
        </Modal>
      )}
      {transfer.importing && (
        <Modal
          title="导入工作流"
          busy={transfer.busy}
          onClose={transfer.close}
          description="每条工作流都会新建独立副本。运行前请重新选择输入数据集。"
          footer={
            <>
              {!transfer.uncertain && (
                <button
                  type="button"
                  disabled={transfer.busy}
                  onClick={selectFiles}
                >
                  重选文件
                </button>
              )}
              <button
                type="button"
                disabled={transfer.busy}
                onClick={transfer.close}
              >
                {transfer.uncertain ? "返回列表" : "取消"}
              </button>
              {!transfer.uncertain && (
                <button
                  type="button"
                  className="primary"
                  disabled={transfer.busy || !transfer.valid}
                  onClick={transfer.submit}
                >
                  创建 {transfer.count} 条工作流
                </button>
              )}
            </>
          }
        >
          {transfer.busy && (
            <Feedback kind="loading">
              {transfer.rows.length ? "正在创建…" : "正在检查工作流…"}
            </Feedback>
          )}
          {transfer.error && <Feedback kind="error">{transfer.error}</Feedback>}
          {transfer.rows.length > 0 && (
            <div className="workflow-file-rows">
              {transfer.rows.map((row) => (
                <div className="workflow-file-row" key={row.number}>
                  <input
                    type="checkbox"
                    aria-label={"选择第 " + row.number + " 条工作流"}
                    checked={row.selected}
                    disabled={
                      transfer.busy || transfer.uncertain || !!row.problem
                    }
                    onChange={(event) =>
                      transfer.edit(row.number, {
                        selected: event.target.checked,
                      })
                    }
                  />
                  <div>
                    {row.problem ? (
                      <>
                        <strong>
                          {row.name || "第 " + row.number + " 条工作流"}
                        </strong>
                        <small className="danger">{row.problem}</small>
                      </>
                    ) : (
                      <>
                        <input
                          type="text"
                          aria-label={"第 " + row.number + " 条工作流名称"}
                          value={row.name}
                          disabled={
                            !row.selected || transfer.busy || transfer.uncertain
                          }
                          onChange={(event) =>
                            transfer.edit(row.number, {
                              name: event.target.value,
                            })
                          }
                        />
                        <small>
                          {row.inputs} 路输入 · {row.operators} 个工作节点 ·{" "}
                          {row.draft ? "草稿 · " + row.draft : "待选择输入"}
                        </small>
                        {row.check_source && (
                          <small>请核对机位或数据集字段。</small>
                        )}
                        {row.selected &&
                          (!row.name.trim() ||
                            Array.from(row.name.trim()).length > 80) && (
                            <small className="danger">
                              请输入 1 至 80 字的名称。
                            </small>
                          )}
                      </>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </Modal>
      )}
    </>
  );
}
