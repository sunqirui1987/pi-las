/** 装配独立测试弹窗的表单与回执，保留下一次测试选用的结果。 */
"use client";

import { useState } from "react";
import type { ModelTestSelection } from "../../adapters/admin/model-tests";
import { ModelTestForm } from "./model-test-form";
import { ModelTestReceipt } from "./model-test-receipt";
import type { useModelTest } from "./use-model-test";
import "./model-test.css";

/** 受理后展示回执；已验证的结果可以在同一授权链里继续测试。 */
export function ModelTestPanel({
  test,
  modelId,
}: {
  test: ReturnType<typeof useModelTest>;
  modelId?: string;
}) {
  const [initialSelection, setInitialSelection] =
    useState<Partial<ModelTestSelection>>();
  const [showPreview, setShowPreview] = useState(false);

  /** 开启新表单，清除旧回执地址和外发确认。 */
  function next(selection?: Partial<ModelTestSelection>) {
    setInitialSelection(selection);
    setShowPreview(false);
    test.clear();
  }

  if (!test.testId) {
    return (
      <ModelTestForm
        initialSelection={initialSelection}
        modelId={modelId}
        test={test}
      />
    );
  }
  return (
    <ModelTestReceipt
      test={test}
      previewOpen={showPreview}
      onTogglePreview={() => setShowPreview((open) => !open)}
      onNext={next}
    />
  );
}
