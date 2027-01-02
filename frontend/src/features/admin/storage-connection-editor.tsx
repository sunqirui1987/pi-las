"use client";

import { ExternalLink } from "lucide-react";
import {
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type FormEvent,
} from "react";
import {
  readConnectionSettings,
  saveConnection,
  type Grant,
  type StoragePurpose,
} from "../../adapters/admin/admin";
import { ApiError } from "../../adapters/shared/http";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { field, useTask } from "../shared/use-task";

/** 下载地址校验失败时，记录网关指出的表单字段和说明。 */
type DownloadFieldError = {
  field: "s3_endpoint" | "download_domain";
  message: string;
};

/** 新建或配置一个共享存储连接，关闭弹窗即丢弃密钥和未保存输入。 */
export function StorageConnectionEditor({
  purpose,
  title,
  item,
  onClose,
  onSaved,
}: {
  purpose: StoragePurpose;
  title: string;
  item?: Grant;
  /** 关闭弹窗并丢弃尚未保存的配置。 */
  onClose: () => void;
  /** 保存成功后关闭弹窗并刷新存储列表。 */
  onSaved: () => void;
}) {
  const id = item?.id;
  const isResult = purpose === "result";
  const formID = useId();
  const endpointInput = useRef<HTMLInputElement>(null);
  const domainInput = useRef<HTMLInputElement>(null);
  const [downloadError, setDownloadError] = useState<DownloadFieldError>();
  const task = useTask();

  /** 仅配置已有连接时读取凭证；弹窗关闭后取消请求。 */
  const load = useCallback(
    (signal: AbortSignal) =>
      id ? readConnectionSettings(id, signal) : Promise.resolve(undefined),
    [id],
  );
  const settings = useResource(load);
  const ready = !item || !!settings.value;
  const credentialsNeedUpdate = settings.value?.credentials_need_update;
  const endpointError = downloadError?.field === "s3_endpoint";
  const domainError = downloadError?.field === "download_domain";

  /** 等提交结束、字段可编辑后，将焦点和正文滚动位置移到出错字段。 */
  useEffect(() => {
    if (task.busy || !downloadError) return;
    const input = endpointError ? endpointInput.current : domainInput.current;
    input?.focus({ preventScroll: true });
    input?.closest(".storage-field")?.scrollIntoView({ block: "nearest" });
  }, [downloadError, endpointError, task.busy]);

  /** 提交当前表单的密钥对；配置更新失败时保留输入供重试。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    setDownloadError(undefined);
    void task.run(async () => {
      try {
        await saveConnection(
          {
            purpose,
            bucket: field(data, "bucket").trim(),
            prefix: field(data, "prefix").trim(),
            s3_endpoint: field(data, "s3_endpoint").trim(),
            download_domain: field(data, "download_domain").trim(),
            access_key: field(data, "access_key"),
            secret_key: field(data, "secret_key"),
          },
          id,
        );
      } catch (failure) {
        if (failure instanceof ApiError) {
          const { field: invalidField } = failure.problem;
          if (
            invalidField === "s3_endpoint" ||
            invalidField === "download_domain"
          ) {
            setDownloadError({ field: invalidField, message: failure.message });
            return;
          }
        }
        throw failure;
      }
      onSaved();
    });
  }

  return (
    <Modal
      title={(item ? "配置" : "添加") + title}
      description={
        item
          ? "更新访问地址或密钥。空间和目录不可修改。"
          : "填写七牛空间、目录和访问方式。"
      }
      className="storage-modal"
      busy={task.busy}
      onClose={onClose}
      footer={
        <>
          {task.error && <Feedback kind="error">{task.error}</Feedback>}
          <button type="button" disabled={task.busy} onClick={onClose}>
            取消
          </button>
          <button
            className="primary"
            type="submit"
            form={formID}
            disabled={!ready || task.busy}
          >
            {task.busy ? "正在保存…" : "保存连接"}
          </button>
        </>
      }
    >
      {item && <ResourceFeedback {...settings} />}
      {credentialsNeedUpdate && (
        <Feedback kind="error">
          无法读取已保存的凭证。请重新填写此连接的 Access Key 和 Secret Key。
        </Feedback>
      )}
      {ready && (
        <form id={formID} onSubmit={submit}>
          <fieldset
            className="admin-settings storage-form"
            disabled={task.busy}
          >
            <section
              className="storage-section"
              aria-labelledby="storage-location-title"
            >
              <div className="storage-section-heading">
                <h3 id="storage-location-title">存储位置</h3>
                <a
                  href="https://portal.qiniu.com/kodo/bucket"
                  target="_blank"
                  rel="noreferrer"
                >
                  七牛空间管理 <ExternalLink size={14} aria-hidden />
                </a>
              </div>
              <p className="storage-hint">
                {isResult
                  ? "填写专用于保存处理结果的目录。"
                  : "成员可选择此目录下的录制。"}
              </p>
              <div className="storage-fields">
                <div className="storage-field">
                  <label>
                    <span>空间</span>
                    <input
                      name="bucket"
                      data-initial-focus={!item || undefined}
                      defaultValue={item?.bucket}
                      readOnly={!!item}
                      placeholder={
                        isResult ? "robot-results" : "robot-datasets"
                      }
                      aria-describedby="storage-bucket-hint"
                      required
                    />
                  </label>
                  <p id="storage-bucket-hint" className="storage-hint">
                    复制七牛空间名称。
                  </p>
                </div>
                <div className="storage-field">
                  <label>
                    <span>目录前缀</span>
                    <input
                      name="prefix"
                      defaultValue={item?.prefix}
                      readOnly={!!item}
                      placeholder={
                        isResult ? "pilas/" : "pilas/input/raw/imports/"
                      }
                      aria-describedby="storage-prefix-hint"
                      required
                    />
                  </label>
                  <p id="storage-prefix-hint" className="storage-hint">
                    {isResult
                      ? "填写公共根目录，以 / 结尾。系统自动追加 input/ 和 output/，无需分别配置。"
                      : "填写只读录制目录，以 / 结尾。"}
                  </p>
                </div>
              </div>
            </section>
            <section
              className="storage-section storage-form-divider"
              aria-labelledby="storage-download-title"
            >
              <div className="storage-section-heading">
                <h3 id="storage-download-title">
                  {isResult ? "访问地址" : "存储与访问"}
                </h3>
              </div>
              <p id="storage-download-hint" className="storage-hint">
                {isResult
                  ? "结果存储使用七牛官方 HTTPS S3 区域端点。"
                  : "后台上传和下载使用 S3 区域端点。访问域名仅用于浏览器播放。"}
              </p>
              <div className="storage-fields">
                <div className="storage-field">
                  <label>
                    <span>S3 区域端点</span>
                    <input
                      ref={endpointInput}
                      name="s3_endpoint"
                      type="url"
                      autoComplete="off"
                      required
                      defaultValue={settings.value?.s3_endpoint}
                      placeholder="https://s3.cn-south-1.qiniucs.com"
                      aria-invalid={endpointError || undefined}
                      aria-describedby={
                        "storage-download-hint storage-endpoint-hint" +
                        (endpointError ? " storage-endpoint-error" : "")
                      }
                      onChange={() =>
                        endpointError && setDownloadError(undefined)
                      }
                    />
                  </label>
                  <p id="storage-endpoint-hint" className="storage-hint">
                    从空间概览复制七牛官方 S3 端点，不带路径。
                  </p>
                  {endpointError && (
                    <p
                      id="storage-endpoint-error"
                      className="storage-field-error"
                      role="alert"
                    >
                      {downloadError.message}
                    </p>
                  )}
                </div>
                {!isResult && (
                  <div className="storage-field">
                    <label>
                      <span>访问域名</span>
                      <input
                        ref={domainInput}
                        name="download_domain"
                        type="text"
                        inputMode="url"
                        autoComplete="off"
                        defaultValue={settings.value?.download_domain}
                        placeholder="https://download.example.com"
                        aria-invalid={domainError || undefined}
                        aria-describedby={
                          "storage-download-hint storage-domain-hint" +
                          (domainError ? " storage-domain-error" : "")
                        }
                        onChange={() =>
                          domainError && setDownloadError(undefined)
                        }
                      />
                    </label>
                    <p id="storage-domain-hint" className="storage-hint">
                      可填写任意 HTTP 或 HTTPS 域名。省略协议时使用
                      HTTPS，留空时使用 S3 地址。
                    </p>
                    {domainError && (
                      <p
                        id="storage-domain-error"
                        className="storage-field-error"
                        role="alert"
                      >
                        {downloadError.message}
                      </p>
                    )}
                  </div>
                )}
              </div>
            </section>
            <section
              className="storage-section storage-form-divider"
              aria-labelledby="storage-credentials-title"
            >
              <div className="storage-section-heading">
                <h3 id="storage-credentials-title">访问凭证</h3>
                <a
                  href="https://portal.qiniu.com/developer/user/key"
                  target="_blank"
                  rel="noreferrer"
                >
                  七牛密钥管理 <ExternalLink size={14} aria-hidden />
                </a>
              </div>
              <p id="storage-credentials-hint" className="storage-hint">
                {item && !credentialsNeedUpdate
                  ? "可保留现有密钥；更换时请同时填写同一对 AK 和 SK。"
                  : isResult
                    ? "填写对结果目录有读写权限的 AK 和 SK。上传后会回读校验。"
                    : "填写有权访问此空间的同一对 AK 和 SK。"}
              </p>
              <div className="storage-fields">
                <label>
                  <span>Access Key</span>
                  <input
                    name="access_key"
                    type="text"
                    defaultValue={settings.value?.access_key}
                    spellCheck={false}
                    autoCapitalize="none"
                    autoComplete="off"
                    aria-describedby="storage-credentials-hint"
                    required
                  />
                </label>
                <label>
                  <span>Secret Key</span>
                  <input
                    name="secret_key"
                    type="text"
                    defaultValue={settings.value?.secret_key}
                    spellCheck={false}
                    autoCapitalize="none"
                    autoComplete="off"
                    aria-describedby="storage-credentials-hint"
                    required
                  />
                </label>
              </div>
            </section>
          </fieldset>
        </form>
      )}
    </Modal>
  );
}
