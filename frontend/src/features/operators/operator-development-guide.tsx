/** 从本地文本算子讲解定义、执行和登记，只展示源码和命令。 */
"use client";

import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { PageHeading } from "../../components/page-heading";
import { OperatorCode } from "./operator-code";
import {
  definitionCode,
  schemaCode,
  inputCode,
  inputExample,
  outputCode,
  outputExample,
  releaseCode,
  taskCode,
  testCode,
} from "./operator-development-examples";

const chapters = {
  examples: "准备输入和输出",
  definition: "声明算子",
  workflow: "接入工作节点",
  executor: "实现执行器",
  release: "加入发布清单",
  verification: "测试与登记",
  external: "接入外部服务",
};

/** 目录和标题共用章节标识，保证复制章节地址后仍能定位。 */
function Chapter({
  id,
  children,
}: {
  id: keyof typeof chapters;
  children: ReactNode;
}) {
  return (
    <section aria-labelledby={id}>
      <h2 id={id}>{chapters[id]}</h2>
      {children}
    </section>
  );
}

/** 按文件展开完整源码，复制时只包含文件正文。 */
function SourceFile({
  name,
  description,
  code,
}: {
  name: string;
  description: string;
  code: string;
}) {
  return (
    <details className="guide-source">
      <summary>
        <ChevronRight size={16} aria-hidden />
        <code>{name}</code>
        <span>{description}</span>
      </summary>
      <OperatorCode language="Go" label={"复制 " + name} code={code} />
    </details>
  );
}

/** 以可离线运行的同一组样例串联开发步骤，外发约束单独说明。 */
export function OperatorDevelopmentGuide() {
  return (
    <div className="operator-guide">
      <PageHeading
        title="算子开发文档"
        back={{ href: "/operators", label: "返回算子广场" }}
        description="用 Go 新增一个文本规范化算子，从编写第一组示例到在广场验证结果。"
      />
      <div className="guide-layout">
        <nav aria-label="开发文档目录">
          <h2>本页目录</h2>
          <ol>
            {Object.entries(chapters).map(([id, title]) => (
              <li key={id}>
                <a href={"#" + id}>{title}</a>
              </li>
            ))}
          </ol>
        </nav>
        <article>
          <Chapter id="examples">
            <p>
              示例算子 <code>normalize_text</code> 在本地处理一条 JSON
              字符串，去掉首尾空白，把连续空白合并为一个空格。它不需要模型、存储或
              API Key。
            </p>
            <p>
              在仓库中新建 <code>api/service/operator/normalizetext/</code>，
              将下面两个文件放进它的 <code>examples/</code>{" "}
              子目录。保留双引号和空格，文件中只写业务数据。
            </p>
            <div className="guide-pair">
              <OperatorCode
                language="examples/input.json"
                label="复制输入示例"
                code={inputExample}
              />
              <OperatorCode
                language="examples/output.json"
                label="复制输出示例"
                code={outputExample}
              />
            </div>
          </Chapter>

          <Chapter id="definition">
            <p>
              在 <code>normalizetext/</code> 下创建以下 Go 文件。
              <code>Definition()</code> 返回的 <code>TaskDefinition</code>
              同时生成广场卡片、API 接入文档和在线测试初值。选择唯一且稳定的
              ID，计算或映射规则变化时更新{" "}
              <code>Dependency.ConfigRevision</code>。
            </p>
            <SourceFile
              name="definition.go"
              description="声明字段并嵌入成对示例"
              code={definitionCode}
            />
            <ul>
              <li>
                <code>InputType</code> 必须与输入示例的 JSON
                顶层类型相符。仅对象输入可声明 <code>Parameters</code>
                ，示例须包含所有必填字段。
              </li>
              <li>
                <code>ExamplePair</code> 的输入和输出各限 512 KiB。提供多个{" "}
                <code>TestExamples</code> 时，第一对要与默认示例逐字节一致。
              </li>
            </ul>
          </Chapter>

          <Chapter id="workflow">
            <p>
              在同一个算子目录添加 <code>schema.go</code>。通过{" "}
              <code>Definition().Workflow</code>{" "}
              声明节点版本、模板和输入输出。只提供独立调用时省略该字段。公共层负责类型检查、逐条取值和执行，不添加按算子
              ID 分派的分支。
            </p>
            <SourceFile
              name="schema.go"
              description="声明工作流输入和结果"
              code={schemaCode}
            />
            <p>
              空路径表示整个值。对象输入可以按字段声明路径，例如{" "}
              <code>/inputs/annotation</code>。动作时序标注的下游可以选取{" "}
              <code>/segments</code>
              。特殊转换与结果提取在各自算子包里编写纯函数，不读取账号、凭证或数据库。
            </p>
            <p>
              用至少两条内容不同的 Episode 验证映射。每条标注最多 64
              KiB，独立正文上限为 512
              KiB。语义或默认来源变化时升级节点版本。已有运行继续使用受理时的快照。
            </p>
          </Chapter>
          <Chapter id="executor">
            <p>
              按 <code>api/service/operator/task_executor.go</code> 的{" "}
              <code>TaskExecutor</code> 接口实现三个方法。
              <code>ValidateInput</code> 只检查数据，网关启动时也会调用它。
              <code>Submit</code> 从 <code>call.Input</code>{" "}
              读取一条输入，同步完成后返回 <code>Output</code>
              。本例没有上游任务，<code>Poll</code> 应明确返回错误。
            </p>
            <div className="guide-files">
              <SourceFile
                name="input.go"
                description="校验类型、空白和字符数"
                code={inputCode}
              />
              <SourceFile
                name="output.go"
                description="合并空白并编码结果"
                code={outputCode}
              />
              <SourceFile
                name="task.go"
                description="构造执行器并实现三个方法"
                code={taskCode}
              />
              <SourceFile
                name="task_test.go"
                description="验证公开示例和输入边界"
                code={testCode}
              />
            </div>
            <p>
              在仓库根目录运行以下命令。测试通过后再接入发布清单，便于区分业务错误和装配错误。
            </p>
            <OperatorCode
              language="Shell"
              label="复制单元测试命令"
              code={
                "gofmt -w api/service/operator/normalizetext/*.go\ngo test -count=1 ./api/service/operator/normalizetext"
              }
            />
          </Chapter>

          <Chapter id="release">
            <p>
              打开 <code>api/service/operator/builtin/tasks.go</code>
              ，在导入区加入
              <code>
                "github.com/sunqirui1987/pi-las/api/service/operator/normalizetext"
              </code>
              。 把下面一项追加到 <code>releases()</code>{" "}
              返回的切片里。迁移和网关都会离线校验契约与示例，构造函数不得访问外部服务。
            </p>
            <OperatorCode
              language="builtin/tasks.go · releases()"
              label="复制发布项"
              code={releaseCode}
            />
            <p>
              平台已负责鉴权、幂等、任务租约和回执。通常无需添加路由、前端卡片或数据库表。本例声明了工作流能力，将生成单步工作节点{" "}
              <code>system:normalize_text</code>{" "}
              v1。在画布为原文选择本条标注或上游文本输出。
            </p>
          </Chapter>

          <Chapter id="verification">
            <p>先同步两处发布清单断言，保留对未登记算子和内部字段的检查。</p>
            <ul>
              <li>
                <code>api/service/operator/task_catalog_test.go</code> 中的{" "}
                <code>TestPublicDefinitions</code> 要检查新增 ID
                和发布数量。此例没有参数表或外发动作，按声明检查可选字段{" "}
                <code>parameters</code> 和 <code>external_action</code>
                ，无需添加虚假字段。
              </li>
              <li>
                <code>api/router/operator_registry_test.go</code> 中的{" "}
                <code>TestOperatorDirectoryUsesWorkspaceRegistry</code>{" "}
                要同步预期目录数量，并确认其他工作台的登记仍不可见。
              </li>
            </ul>
            <p>
              准备好前端依赖，将 <code>PILAS_TEST_DATABASE_URL</code> 指向本地
              PostgreSQL。数据库测试会创建并清理临时 schema。
            </p>
            <OperatorCode
              language="Shell"
              label="复制发布检查命令"
              code={
                "gofmt -w api/service/operator/builtin/tasks.go\ngo test ./api/service/operator/... ./api/service/worknode/...\nmake check\nmake test-db"
              }
            />
            <p>
              检查通过后，确认 <code>configs/config.yaml</code>{" "}
              指向目标开发库，再执行登记并启动网关。<code>make migrate</code>{" "}
              会写入数据库，<code>make run</code> 只核对结构和登记。
            </p>
            <OperatorCode
              language="Shell"
              label="复制登记与启动命令"
              code={"make migrate && make run"}
            />
            <ol>
              <li>
                在广场搜索 <code>normalize_text</code>
                。若网关提示缺少登记，确认迁移和启动使用相同的配置与代码。
              </li>
              <li>
                打开「API
                接入」核对输入输出，再到「在线测试」运行默认示例。回执应为{" "}
                <code>COMPLETED</code>，结果为 <code>{outputExample}</code>。
              </li>
              <li>
                将输入改为 <code>{'"   "'}</code>{" "}
                再运行。应提示输入无效，且不生成新任务。
              </li>
            </ol>
          </Chapter>

          <Chapter id="external">
            <p>
              本地示例到这里就可以运行。需要调用模型或火山数据湖时，按上游协议选择已有实现。
            </p>
            <ul>
              <li>
                <strong>同步视频标注</strong>参考{" "}
                <code>embodiedcaption/actiontimeline/</code>
                。工作流提供视频片段时，声明 <code>EpisodeVideo</code>
                、对象输入和 <code>ModelConnection</code>，并实现{" "}
                <code>EpisodeValidator</code>。
              </li>
              <li>
                <strong>异步任务</strong>参考 <code>las/depth/</code> 和{" "}
                <code>las/task.go</code>。提交只返回 <code>UpstreamID</code>
                ，续查仅使用原编号。处理中返回 <code>Pending: true</code>
                ，完成后校验并返回 <code>Output</code>。
              </li>
            </ul>
            <p>
              在 <code>TaskExecution.Dependency</code> 声明连接和修订，用{" "}
              <code>ExternalData</code>{" "}
              写明发送哪些数据，在线测试由成员逐次确认。凭证由服务端注入，沿用任务绑定的连接修订。禁止在日志中记录凭证、签名地址或样本。
            </p>
            <p>
              外发前必须成功调用 <code>call.BeforeDispatch(ctx)</code>
              ，失败立即返回。已派发但没有可续查的编号且结果不明时，平台以{" "}
              <code>MODEL_RESULT_UNKNOWN</code>{" "}
              结束，禁止重新提交。发布前用模拟上游验证权限、重启后按原编号续查和未知结果不重发。
            </p>
          </Chapter>
        </article>
      </div>
    </div>
  );
}
