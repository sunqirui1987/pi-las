"use client";

import { GitBranch } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { listFlows } from "../../adapters/workflows/workflows";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";

/** 工作流目录将草稿和可运行的版本区分显示。 */
export function WorkflowList() {
  const resource = useResource(listFlows);
  const [query, setQuery] = useState("");
  const items = resource.value?.items.filter((item) =>
    item.name.toLowerCase().includes(query.trim().toLowerCase()),
  );
  return (
    <>
      <PageHeading
        title="工作流"
        description="把数据集、可复用的工作节点与输出数据集连成流程。"
        action={
          <div className="workflow-actions">
            <Link className="button" href="/workflows/nodes">
              工作节点库
            </Link>
            <Link className="button primary" href="/workflows/new">
              创建工作流
            </Link>
          </div>
        }
      />
      <CollectionPanel
        title="全部工作流"
        icon={GitBranch}
        filters={
          <SearchField
            label="搜索工作流"
            placeholder="搜索名称"
            value={query}
            onChange={setQuery}
          />
        }
      >
        <ResourceFeedback {...resource} />
        {items?.length === 0 && (
          <EmptyState
            icon={GitBranch}
            title={query ? "没有匹配的工作流" : "还没有工作流"}
            action={
              query ? (
                <button type="button" onClick={() => setQuery("")}>
                  清空搜索
                </button>
              ) : (
                <Link href="/workflows/new">创建第一个工作流</Link>
              )
            }
          />
        )}
        {!!items?.length && (
          <div className="table-scroll">
            <table className="collection-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>版本</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.workflow_id}>
                    <td>
                      <Link href={"/workflows/" + item.workflow_id}>
                        {item.name}
                      </Link>
                    </td>
                    <td>
                      <span className="pill">
                        {item.latest_version
                          ? "v" + item.latest_version
                          : "草稿"}
                      </span>
                    </td>
                    <td>
                      <Link href={"/workflows/" + item.workflow_id}>
                        {item.editable ? "打开画布" : "查看发布版本"}
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
    </>
  );
}
