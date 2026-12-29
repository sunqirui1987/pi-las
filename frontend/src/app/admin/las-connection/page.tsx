/** 火山数据湖配置页只装配管理员表单。 */
import { LASConnectionSettings } from "../../../features/admin/las-connection-settings";

/** 在管理区权限门内展示 LAS 凭证配置。 */
export default function LASConnectionPage() {
  return <LASConnectionSettings />;
}
