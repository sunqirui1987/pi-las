"use client";

import { Braces, Cpu, Database } from "lucide-react";
import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import { isPrompt } from "../operators/operator-parameter";
import type { Operator } from "../../adapters/operators/catalog";

/** 算子节点展示公开端口及版本，不持有运行配置。 */
export type CanvasNode = Node<
  {
    title: string;
    version: string;
    definition?: Operator;
  },
  "operator"
>;

/** 根据端口定义渲染可连接的 React Flow 节点。 */
export function OperatorNode({ data, selected }: NodeProps<CanvasNode>) {
  const inputs = Object.entries(data.definition?.inputs ?? {});
  const outputs = Object.entries(data.definition?.outputs ?? {});
  const model =
    data.definition?.category === "大模型" ||
    Object.entries(data.definition?.parameters_schema.properties ?? {}).some(
      ([, spec]) => isPrompt(spec),
    );
  const datasetInput = data.definition?.operator_id === "pi.dataset_read";
  const Icon = datasetInput ? Database : model ? Cpu : Braces;
  const version = datasetInput ? "输入" : "v" + data.version;
  return (
    <article className={selected ? "canvas-node selected" : "canvas-node"}>
      <div className="canvas-node-heading">
        <Icon size={16} aria-hidden />
        <strong>{data.title}</strong>
        <span className="pill">{version}</span>
      </div>
      {!data.definition && <p className="muted">算子版本不可用</p>}
      <div className="port-grid">
        <div>
          {inputs.map(([name, port]) => (
            <div className="port input-port" key={name}>
              <Handle id={name} type="target" position={Position.Left} />
              <span title={port.data_type + " · " + port.unit}>{name}</span>
            </div>
          ))}
        </div>
        <div>
          {outputs.map(([name, port]) => (
            <div className="port output-port" key={name}>
              <span title={port.data_type + " · " + port.unit}>{name}</span>
              <Handle id={name} type="source" position={Position.Right} />
            </div>
          ))}
        </div>
      </div>
    </article>
  );
}
