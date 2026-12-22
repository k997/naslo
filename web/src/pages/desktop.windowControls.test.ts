import { describe, expect, it } from "vitest";
import { renderDesktopPage } from "./desktop.ts";
import { windowManager } from "../wm/windowManager.ts";

/** 窗口控制按钮的点击在「按下→回声→抬起」全链后仍须生效(naslo-739g
 * e2e 红的机制钉):20g0 起窗口内任意 mousedown→focus 触发一次 store
 * 回声,syncWindowEl 若无条件 replaceChildren 换图标,真实浏览器会在
 * down/up 之间换掉图标节点、丢掉整个 click。钉两件事:①down→click 后
 * 状态翻转到 maximized;②同一按钮节点跨回声存活(不重建窗口 DOM)。 */
describe("window controls survive the mousedown-focus echo", () => {
  it("a maximize click lands after the winEl mousedown focus", () => {
    document.body.replaceChildren();
    const page = renderDesktopPage(document.body);
    try {
      windowManager.getState().open("settings");
      const win = document.querySelector<HTMLElement>('.window[data-app-id="settings"]');
      expect(win).not.toBeNull();
      const btn = win!.querySelector<HTMLElement>('[data-testid^="window-maximize-"]');
      expect(btn).not.toBeNull();
      btn!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      btn!.click();
      expect(win!.dataset["status"]).toBe("maximized");
      // 同一节点跨回声存活:第二次点击走 unmaximize 分支(图标节点若被
      // 换,click 仍须落在按钮上)。
      btn!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      btn!.click();
      expect(win!.dataset["status"]).toBe("normal");
    } finally {
      page.destroy();
    }
  });
});
