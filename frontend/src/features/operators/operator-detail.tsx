/** 装配同一个算子的 API 接入与在线测试。 */
"use client";

import { Code2, FileQuestion, FlaskConical, List } from "lucide-react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { operatorPath } from "../../adapters/operators/catalog";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useAccount } from "../accounts/session-boundary";
import { OperatorSetup } from "./operator-setup";
import { OperatorTest } from "./operator-test";
import { OperatorApiGuide } from "./operator-api-guide";
import { OperatorMark } from "./operator-mark";
import { useOperatorDetail } from "./use-catalog";

/** 按当前 API 操作通用的章节跳转，不改变 Submit 或 Poll。 */
function SectionLinks({
  comparison,
  limits,
}: {
  comparison: boolean;
  limits: boolean;
}) {
  const sections = [
    ...(comparison ? [["video-comparison", "效果展示"]] : []),
    ...(limits ? [["operator-limits", "算子限制"]] : []),
    ["api-request", "请求正文"],
    ["api-parameters", "请求参数"],
    ["api-auth", "鉴权与请求头"],
    ["api-example", "cURL 调用示例"],
    ["api-response", "返回说明"],
    ["api-errors", "错误码"],
  ];
  return (
    <details className="operator-section-nav">
      <summary aria-label="页内目录">
        <List size={18} aria-hidden />
        目录
      </summary>
      <nav aria-label="详情章节">
        {sections.map(([id, label]) => (
          <a
            key={id}
            href={"#" + id}
            onClick={(event) => {
              event.currentTarget.closest("details")?.removeAttribute("open");
            }}
          >
            {label}
          </a>
        ))}
      </nav>
    </details>
  );
}

/** 切换文档与测试时保留表单和轮询；任务地址刷新后仍能恢复。 */
export function OperatorDetail({
  operatorID,
  initialTask,
}: {
  operatorID: string;
  initialTask?: string;
}) {
  const details = useOperatorDetail(operatorID);
  const account = useAccount();
  const query = useSearchParams();
  const item = details.value;
  const view = query.get("view");
  const testing = view === "test" || (!view && Boolean(query.get("task")));
  const path = operatorPath(operatorID);
  const testParams = new URLSearchParams(query.toString());
  testParams.set("view", "test");
  const apiParams = new URLSearchParams(query.toString());
  apiParams.delete("view");
  if (apiParams.has("task")) {
    apiParams.set("view", "api");
  }
  const apiQuery = apiParams.toString();
  const apiLink = apiQuery ? path + "?" + apiQuery : path;
  const testLink = path + "?" + testParams.toString();
  const admin = account.role === "platform_admin";

  /** 同页切换只更新地址，避免重新装配正在使用的测试表单。 */
  function changeView(href: string) {
    window.history.replaceState(null, "", href);
  }

  return (
    <div className="operator-detail" data-testing={testing}>
      <div className="operator-detail-banner">
        <PageHeading
          title={item?.name ?? "算子详情"}
          back={{ href: "/operators", label: "返回算子广场" }}
          action={
            item && (
              <nav className="operator-detail-tabs" aria-label="算子详情视图">
                <Link
                  href={apiLink}
                  aria-current={testing ? undefined : "page"}
                  onNavigate={(event) => {
                    event.preventDefault();
                    changeView(apiLink);
                  }}
                >
                  <Code2 size={16} aria-hidden /> API 接入
                </Link>
                {item.missing_connection &&
                !query.has("task") &&
                !initialTask ? (
                  <button type="button" disabled>
                    <FlaskConical size={16} aria-hidden /> 在线测试
                  </button>
                ) : (
                  <Link
                    href={testLink}
                    aria-current={testing ? "page" : undefined}
                    onNavigate={(event) => {
                      event.preventDefault();
                      changeView(testLink);
                    }}
                  >
                    <FlaskConical size={16} aria-hidden /> 在线测试
                  </Link>
                )}
              </nav>
            )
          }
        />
      </div>
      <ResourceFeedback {...details} />
      {item === null && (
        <div className="card">
          <EmptyState
            icon={FileQuestion}
            title="算子不存在"
            description="当前工作台没有这个算子。"
            action={<Link href="/operators">查看算子广场</Link>}
          />
        </div>
      )}
      {item && (
        <div className="operator-detail-shell">
          <div className="operator-identity">
            <OperatorMark icon={item.icon} />
            <div className="operator-identity-data">
              <div>
                <span>算子 ID</span> <code>{item.operator_id}</code>
              </div>
              <div className="operator-identity-tags">
                <span className="operator-tag">{item.category}</span>
              </div>
            </div>
            {!testing && (
              <SectionLinks
                comparison={Boolean(item.video_demo || item.result_view)}
                limits={Boolean(item.limits?.length)}
              />
            )}
          </div>
          <div className="operator-detail-main">
            {item.missing_connection && (
              <OperatorSetup items={[item]} refresh={details.refresh} detail />
            )}
            <div hidden={testing}>
              <OperatorApiGuide item={item} admin={admin} visible={!testing} />
            </div>
            <div hidden={!testing}>
              <OperatorTest
                visible={testing}
                item={item}
                initialTask={initialTask}
              />
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
