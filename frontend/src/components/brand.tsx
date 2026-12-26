import { Workflow } from "lucide-react";

/** 展示登录页与工作台共同的 PI-LAS 标识。 */
export function Brand() {
  return (
    <div className="brand">
      <span className="brand-mark">
        <Workflow size={20} aria-hidden />
      </span>
      <span>PI-LAS</span>
    </div>
  );
}
