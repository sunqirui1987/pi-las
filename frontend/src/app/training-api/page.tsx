/** 发布训练路由只装配控制台外壳和训练接入页。 */
import { ConsoleShell } from "../_components/console-shell";
import { TrainingGuide } from "../../features/training-api/training-guide";

/** 允许从数据集详情带入一个待核验的登记编号。 */
export default async function TrainingPage({
  searchParams,
}: {
  searchParams: Promise<{ dataset?: string | string[] }>;
}) {
  const { dataset } = await searchParams;
  return (
    <ConsoleShell active="training-api">
      <TrainingGuide initial={typeof dataset === "string" ? dataset : ""} />
    </ConsoleShell>
  );
}
