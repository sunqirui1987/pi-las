/** 在版本详情就地打开测试；关闭窗口只收起界面，已受理的测试继续运行。 */
"use client";

import { useEffect, useState } from "react";
import type { Operator } from "../../adapters/operators/catalog";
import { Modal } from "../../components/modal";
import { portLabel } from "./port-labels";
import { OperatorRunPanel } from "./operator-run-panel";
import { useOperatorRun } from "./use-operator-run";

/** 打开数据集算子测试并显示当前管理员的回执。 */
export function OperatorTest({
  item,
  initialRun,
  onSuccess,
}: {
  item: Operator;
  initialRun?: string;
  onSuccess: () => void;
}) {
  const [open, setOpen] = useState(Boolean(initialRun));
  const run = useOperatorRun(item.operator_id, item.version, initialRun);
  useRefreshAfterSuccess(run.result?.status, onSuccess);
  const inputTypes = [
    ...new Set(
      Object.values(item.inputs).map((port) => portLabel(port.data_type)),
    ),
  ];
  return (
    <>
      <button type="button" className="primary" onClick={() => setOpen(true)}>
        测试算子
      </button>
      {open && (
        <Modal
          title="测试算子"
          description={[item.name, "版本 " + item.version, ...inputTypes].join(
            " · ",
          )}
          busy={run.busy}
          wide={Boolean(run.runID)}
          className={run.runID ? "model-test-receipt-dialog" : undefined}
          onClose={() => setOpen(false)}
        >
          <OperatorRunPanel item={item} run={run} />
        </Modal>
      )}
    </>
  );
}

/** 测试已持久化成功后才刷新版本，可用性以服务端状态为准。 */
function useRefreshAfterSuccess(
  status: string | undefined,
  onSuccess: () => void,
) {
  useEffect(() => {
    if (status === "SUCCEEDED") onSuccess();
  }, [status, onSuccess]);
}
