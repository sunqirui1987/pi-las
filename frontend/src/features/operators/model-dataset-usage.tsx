/** 说明大模型算子的整批数据集运行路径，与单 Episode 测试区分。 */
import Link from "next/link";

/** 只在当前版本可用时提供工作流入口，正式运行仍由工作流页面发起。 */
export function ModelDatasetUsage({ available }: { available: boolean }) {
  return (
    <section className="card" aria-label="运行完整数据集">
      <h2>运行完整数据集</h2>
      <p>
        输入一份 LeRobot V3 数据集。算子逐条检查 Episode，在输出的 LeRobot V3
        数据集中保留原视频和轨迹，并附上每条 Episode 的标签。
      </p>
      {!available && <p>请先由管理员用数据集中的一个 Episode 测试此版本。</p>}
      <p>
        版本启用后，在画布连接「数据集输入 →
        大模型算子」，保存工作流版本；运行时选择输入数据集和结果保存区。
      </p>
      {available && <Link href="/workflows">前往工作流</Link>}
    </section>
  );
}
