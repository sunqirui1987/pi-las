/** 在线测试的文件地址编辑与录制空间选择，不在页面预取用户输入的媒体。 */
import { CheckCircle2, CloudUpload, FileUp, Link2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Modal } from "../../components/modal";
import { Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import {
  replaceMediaAddress,
  testMediaFields,
  type MediaField,
} from "./test-media-fields";
import { useTestUpload } from "./use-test-upload";

/** 为每个地址提供手动编辑和上传入口。弹窗使用原生焦点隔离，避免上传期间切换目标。 */
export function OperatorTestMedia({
  draft,
  onChange,
}: {
  draft: string;
  /** 保留其余 JSON 原文并清除过期校验提示。 */
  onChange: (draft: string) => void;
}) {
  const fields = useMemo(() => testMediaFields(draft), [draft]);
  const [target, setTarget] = useState<MediaField>();
  const [uploaded, setUploaded] = useState<
    Record<string, { name: string; address: string }>
  >({});
  return (
    <>
      {fields.map((field) => {
        const saved = uploaded[field.path];
        return (
          <div className="test-media-field" key={field.path}>
            <label>
              <span>
                {field.label} <code>{field.path}</code>
              </span>
              <span className="test-media-address">
                <Link2 size={16} aria-hidden />
                <input
                  type="text"
                  inputMode="url"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="粘贴 HTTPS 文件地址"
                  value={field.value}
                  onChange={(event) =>
                    onChange(
                      replaceMediaAddress(draft, field, event.target.value),
                    )
                  }
                />
              </span>
            </label>
            <button
              type="button"
              aria-haspopup="dialog"
              aria-label={"上传文件 " + field.path}
              onClick={() => setTarget(field)}
            >
              <FileUp size={16} aria-hidden />
              上传文件
            </button>
            {saved?.address === field.value && (
              <small role="status">
                <CheckCircle2 size={14} aria-hidden />
                {saved.name} 已上传，链接有效期 1 小时
              </small>
            )}
          </div>
        );
      })}
      {target && (
        <UploadDialog
          field={target}
          onClose={() => setTarget(undefined)}
          onUploaded={(address, name) => {
            onChange(replaceMediaAddress(draft, target, address));
            setUploaded({ ...uploaded, [target.path]: { name, address } });
            setTarget(undefined);
          }}
        />
      )}
    </>
  );
}

/** 用户确认目标和文件后才写入共享空间，关闭或取消不改变输入。 */
function UploadDialog({
  field,
  onClose,
  onUploaded,
}: {
  field: MediaField;
  /** 关闭对话框，保留草稿。 */
  onClose: () => void;
  /** 回填签名地址并在本次页面显示本地文件名。 */
  onUploaded: (address: string, name: string) => void;
}) {
  const state = useTestUpload(field.accept, onUploaded);
  /** 显式取消也能停止正在传输的文件流。 */
  function close() {
    state.cancel();
    onClose();
  }
  return (
    <Modal
      title="上传测试文件"
      className="test-upload-dialog"
      description={"上传后自动填写 " + field.path + "，运行测试前仍可修改。"}
      onClose={close}
      footer={
        <>
          <button type="button" onClick={close}>
            {state.busy ? "取消上传" : "取消"}
          </button>
          <button
            type="button"
            className="primary"
            disabled={!state.file || !state.selected || state.busy}
            onClick={() => void state.upload()}
          >
            {state.busy ? "正在上传…" : "上传并填入"}
          </button>
        </>
      }
    >
      <ResourceFeedback {...state.locations} />
      {state.locations.value &&
        (state.roots.length ? (
          <>
            <label>
              录制空间
              <select
                data-initial-focus
                disabled={state.busy}
                value={state.selected}
                onChange={(event) => state.setSource(event.target.value)}
              >
                {!state.selected && <option value="">请选择录制空间</option>}
                {state.roots.map((root) => (
                  <option key={root.connection_id} value={root.connection_id}>
                    {root.bucket} / {root.prefix}
                  </option>
                ))}
              </select>
            </label>
            <label className="test-file-picker">
              <CloudUpload aria-hidden size={26} />
              <strong>{state.file ? state.file.name : "选择本地文件"}</strong>
              <span>
                {state.file
                  ? (state.file.size / 1024 / 1024).toFixed(2) +
                    " MiB · 点击更换"
                  : "点击选择或拖放到这里"}
              </span>
              <small>{field.accept.split(",").join(" · ")}　最多 256 MiB</small>
              <input
                type="file"
                accept={field.accept}
                disabled={state.busy}
                aria-label="选择本地文件"
                onChange={(event) => state.chooseFile(event.target.files)}
              />
            </label>
            <small>
              文件保存在共享录制空间的 _operator-tests/
              目录，不会创建数据集。读取链接有效期 1 小时。
            </small>
          </>
        ) : (
          <Feedback kind="error">
            暂无可用的录制空间，请联系管理员在「存储管理」中配置录制来源。
          </Feedback>
        ))}
      {state.busy && <progress aria-label="正在上传文件" />}
      {state.error && <Feedback kind="error">{state.error}</Feedback>}
    </Modal>
  );
}
