/** 为每个 Node 测试文件创建独立 DOM。样式由 Next 构建验证，交互测试不加载样式表。 */
import { registerHooks } from "node:module";
import { JSDOM } from "jsdom";

registerHooks({
  /** TypeScript 测试构建不复制样式，样式副作用不参与 DOM 断言。 */
  resolve(specifier, context, nextResolve) {
    if (specifier.endsWith(".css")) {
      return {
        url: new URL("./styles.mjs", import.meta.url).href,
        shortCircuit: true,
      };
    }
    return nextResolve(specifier, context);
  },
});
const { window } = new JSDOM("<!doctype html><html><body></body></html>", {
  url: "http://localhost/",
  pretendToBeVisual: true,
});
globalThis.window = window;
globalThis.self = window;
for (const key of [
  "document",
  "location",
  "history",
  "HTMLElement",
  "Element",
  "Node",
  "HTMLInputElement",
  "HTMLVideoElement",
  "HTMLMediaElement",
  "SVGElement",
  "MutationObserver",
  "FormData",
  "MouseEvent",
  "Event",
  "CustomEvent",
  "getComputedStyle",
  "requestAnimationFrame",
  "cancelAnimationFrame",
]) {
  globalThis[key] = window[key];
}
/** jsdom 没有原生模态层，仅模拟打开和关闭状态。 */
window.HTMLDialogElement.prototype.showModal = function showModal() {
  this.open = true;
};
/** 关闭后由组件自行恢复之前的焦点。 */
window.HTMLDialogElement.prototype.close = function close() {
  this.open = false;
};
/** 无布局引擎，保留调用接口供错误字段定位。 */
window.HTMLElement.prototype.scrollIntoView = function scrollIntoView() {};
/** 无自动播放线程，允许组件在卸载时执行原生暂停操作。 */
window.HTMLMediaElement.prototype.pause = function pause() {};
/** 收起工作流菜单，不模拟浏览器的浮层布局。 */
window.HTMLElement.prototype.hidePopover = function hidePopover() {
  this.hidden = true;
};
/** jsdom 不计算盒模型，画布使用初始尺寸，不模拟真实缩放和拖动。 */
class StaticResizeObserver {
  /** 静态 DOM 没有尺寸变化事件。 */
  observe() {}
  /** 节点删除后没有待处理的通知。 */
  unobserve() {}
  /** 退出时无需取消原生观察。 */
  disconnect() {}
}
globalThis.ResizeObserver = StaticResizeObserver;
window.ResizeObserver = StaticResizeObserver;
/** 为 SVG 缩略图提供有限的视口比例，jsdom 默认没有实际尺寸。 */
for (const [key, value] of [
  ["offsetWidth", 960],
  ["offsetHeight", 640],
]) {
  Object.defineProperty(window.HTMLElement.prototype, key, {
    configurable: true,
    value,
  });
}
