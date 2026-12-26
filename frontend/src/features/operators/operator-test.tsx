/** 在版本详情就地打开测试；关闭窗口只收起界面，已受理的测试继续运行。 */
"use client";

import { useEffect, useState } from "react";
import { Modal } from "../../components/modal";
import { ModelTestPanel } from "./model-test-panel";
import { OperatorRunPanel } from "./operator-run-panel";
import { useModelTest } from "./use-model-test";
import { useOperatorRun } from "./use-operator-run";

/** 广场和管理详情使用同一个测试弹窗；回执链接只恢复查询。 */
export function OperatorTest({
  id,
  version,
  kind,
  initialTest,
  initialRun,
  modelId,
  onSuccess,
}: {
  id: string;
  version: string;
  kind: "model" | "http";
  initialTest?: string;
  initialRun?: string;
  modelId?: string;
  onSuccess: () => void;
}) {
  const initiallyOpen = Boolean(initialTest || initialRun);
  if (kind === "model") {
    return (
      <ModelOperatorTest
        id={id}
        version={version}
        initialTest={initialTest}
        modelId={modelId}
        initiallyOpen={initiallyOpen}
        onSuccess={onSuccess}
      />
    );
  }
  return (
    <HttpOperatorTest
      id={id}
      version={version}
      initialRun={initialRun}
      initiallyOpen={initiallyOpen}
      onSuccess={onSuccess}
    />
  );
}

/** 大模型继续使用单 Episode 证据和隔离结果测试。 */
function ModelOperatorTest({
  id,
  version,
  initialTest,
  modelId,
  initiallyOpen,
  onSuccess,
}: {
  id: string;
  version: string;
  initialTest?: string;
  modelId?: string;
  initiallyOpen: boolean;
  onSuccess: () => void;
}) {
  const [open, setOpen] = useState(initiallyOpen);
  const test = useModelTest(id, version, initialTest);
  useRefreshAfterSuccess(test.result?.status, onSuccess);

  return (
    <>
      <button type="button" className="primary" onClick={() => setOpen(true)}>
        测试算子
      </button>
      {open && (
        <Modal
          title="测试算子"
          description={"版本 " + version + " · 从数据集测试一个 Episode"}
          busy={test.busy}
          onClose={() => setOpen(false)}
        >
          <ModelTestPanel test={test} modelId={modelId} />
        </Modal>
      )}
    </>
  );
}

/** 普通 API 算子使用完整数据集运行，并展示管理员专属 TEST 回执。 */
function HttpOperatorTest({
  id,
  version,
  initialRun,
  initiallyOpen,
  onSuccess,
}: {
  id: string;
  version: string;
  initialRun?: string;
  initiallyOpen: boolean;
  onSuccess: () => void;
}) {
  const [open, setOpen] = useState(initiallyOpen);
  const run = useOperatorRun(id, version, initialRun);
  useRefreshAfterSuccess(run.result?.status, onSuccess);
  return (
    <>
      <button type="button" className="primary" onClick={() => setOpen(true)}>
        测试算子
      </button>
      {open && (
        <Modal
          title="测试算子"
          description={"版本 " + version + " · 完整 LeRobot V3 数据集"}
          busy={run.busy}
          onClose={() => setOpen(false)}
        >
          <OperatorRunPanel run={run} />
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
