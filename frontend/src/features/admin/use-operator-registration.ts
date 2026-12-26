"use client";

import { useRef, useState } from "react";
import {
  registerOperator,
  testOperatorConnection,
  type OperatorInput,
} from "../../adapters/admin/operators";

/** 同一表单保留失败请求的幂等键；编辑表单后生成新键。 */
export function useOperatorRegistration() {
  const pending = useRef(false);
  const last = useRef<{ body: string; key: string } | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [probing, setProbing] = useState(false);
  const [probeResult, setProbeResult] = useState<
    { ok: true } | { ok: false; message: string }
  >();

  /** 只测试当前服务地址；与登记共用提交锁，防止两个操作相互覆盖。 */
  async function probe(baseURL: string) {
    if (pending.current) return;
    pending.current = true;
    setProbing(true);
    setProbeResult(undefined);
    try {
      await testOperatorConnection(baseURL);
      setProbeResult({ ok: true });
    } catch (failure) {
      setProbeResult({
        ok: false,
        message:
          failure instanceof Error ? failure.message : "连接测试失败，请重试。",
      });
    } finally {
      pending.current = false;
      setProbing(false);
    }
  }

  /** 修改服务地址后，结果不再适用。 */
  function clearProbe() {
    setProbeResult(undefined);
  }

  /** 成功后由目录刷新，失败保留填写内容。 */
  async function submit(input: OperatorInput) {
    if (pending.current) return false;
    const body = JSON.stringify(input);
    const key =
      last.current?.body === body ? last.current.key : crypto.randomUUID();
    last.current = { body, key };
    pending.current = true;
    setSaving(true);
    setError("");
    try {
      await registerOperator(input, key);
      return true;
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "登记失败，请重试。",
      );
      return false;
    } finally {
      pending.current = false;
      setSaving(false);
    }
  }

  return { submit, saving, error, probe, probing, probeResult, clearProbe };
}
