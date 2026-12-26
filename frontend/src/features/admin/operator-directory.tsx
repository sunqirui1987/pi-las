/** 管理目录仅展示共享版本的公开信息。 */
"use client";

import { Boxes, Plus } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { operatorVersionPath } from "../../adapters/operators/catalog";
import { listManagedOperators } from "../../adapters/admin/operators";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { portLabel, operatorKindLabel } from "../operators/port-labels";
import { useResource } from "../shared/use-resource";
import { OperatorRegistration } from "./operator-registration";

/** 管理员在此登记平台版本并核对 LeRobot v3 端口。 */
export function OperatorDirectory() {
  const directory = useResource(listManagedOperators);
  const [open, setOpen] = useState(false);
  const [saved, setSaved] = useState(false);
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("");
  const term = query.trim().toLowerCase();
  const rows = directory.value?.filter(
    (item) =>
      (!kind || operatorKindLabel(item) === kind) &&
      [item.name, item.operator_id].some((value) =>
        value.toLowerCase().includes(term),
      ),
  );
  return (
    <div className="admin-workspace">
      <PageHeading
        title="算子管理"
        description="登记普通 API 算子，或通过 AI 智能体连接登记大模型算子。每个登记版本都可在详情页独立测试。"
        action={
          <button
            className="primary"
            onClick={() => {
              setSaved(false);
              setOpen(true);
            }}
          >
            <Plus size={16} aria-hidden />
            登记算子
          </button>
        }
      />
      {saved && <p role="status">算子版本已登记。</p>}
      <CollectionPanel
        title="已登记版本"
        icon={Boxes}
        filters={
          <>
            <SearchField
              label="搜索登记算子"
              placeholder="按名称或标识搜索"
              value={query}
              onChange={setQuery}
            />
            <select
              aria-label="登记算子类型"
              value={kind}
              onChange={(event) => setKind(event.currentTarget.value)}
            >
              <option value="">全部类型</option>
              <option>大模型算子</option>
              <option>普通 API 算子</option>
            </select>
          </>
        }
      >
        <ResourceFeedback {...directory} />
        {rows?.length === 0 && (
          <EmptyState
            icon={Boxes}
            title={term || kind ? "没有匹配的版本" : "暂无登记版本"}
            action={
              (term || kind) && (
                <button
                  onClick={() => {
                    setQuery("");
                    setKind("");
                  }}
                >
                  清空条件
                </button>
              )
            }
          />
        )}
        {rows && rows.length > 0 && (
          <div className="table-scroll">
            <table className="collection-table" aria-label="已登记算子列表">
              <thead>
                <tr>
                  <th scope="col">算子</th>
                  <th scope="col">类型</th>
                  <th scope="col">输入 → 输出</th>
                  <th scope="col">版本</th>
                  <th scope="col">执行状态</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((item) => (
                  <tr key={item.operator_id + "@" + item.version}>
                    <td>
                      <Link
                        href={
                          "/admin" +
                          operatorVersionPath(item.operator_id, item.version)
                        }
                      >
                        {item.name}
                      </Link>
                      <br />
                      <span className="muted">{item.operator_id}</span>
                    </td>
                    <td>{operatorKindLabel(item)}</td>
                    <td>
                      {portLabel(item.inputs.input?.data_type ?? "")} →{" "}
                      {portLabel(item.outputs.output?.data_type ?? "")}
                    </td>
                    <td>{item.version}</td>
                    <td>
                      {item.availability === "AVAILABLE" ? "可用" : "未开放"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
      {open && (
        <OperatorRegistration
          onClose={() => setOpen(false)}
          onSaved={() => {
            setOpen(false);
            setSaved(true);
            directory.retry();
          }}
        />
      )}
    </div>
  );
}
