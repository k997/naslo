// filesScroller.ts — Files 列表滚动容器的唯一定位面(naslo-6tbiy)。
// 排序表头(files-list-header-*)与错误框(files-list-refusal-*)共享
// files-list- 前缀且按 DOM 序排在滚动容器本体之前——裸前缀 .first()
// 抓到的是表头,表头不滚动,scrollTop 赋值是无效写,凡以裸前缀定位滚
// 动面的用例整体假红(本地与 runner 同形复现)。:not 排除后唯一命中
// 容器本体;凡需要滚动/读 scrollTop 的用例一律经本面取定位器,不许再
// 写裸前缀。
import { expect, type Locator, type Page } from "@playwright/test";

const SCROLLER_SELECTOR =
  '[data-testid^="files-list-"]:not([data-testid^="files-list-header"]):not([data-testid^="files-list-refusal"])';

export function filesListScroller(root: Page | Locator): Locator {
  return root.locator(SCROLLER_SELECTOR).first();
}

type ScrollMode = number | "bottom" | "third";

/** 把滚动面滚到给定位置并等它钉住(naslo-6tbiy):首列 setCount 收缩
 * sizer 时浏览器把越界 scrollTop 钳回,赋值与收缩相撞则写无效——每次
 * 迭代重做手势直到读回非零。手势值经 evaluate 的 arg 传参(闭包变量
 * 不跨序列化边界);预算耗尽抛出容器即时指标(scrollTop/scrollHeight/
 * clientHeight),失败现场可读。 */
export async function scrollListAndStick(root: Page | Locator, position: ScrollMode): Promise<void> {
  const deadline = Date.now() + 15_000;
  for (;;) {
    const metrics = await filesListScroller(root).evaluate(
      (el, mode) => {
        el.scrollTop = mode === "bottom" ? el.scrollHeight : mode === "third" ? el.scrollHeight / 3 : mode;
        return { st: el.scrollTop, sh: el.scrollHeight, ch: el.clientHeight };
      },
      position as number | string,
    );
    if (metrics.st > 0) return;
    if (Date.now() > deadline) {
      throw new Error(
        `scrollListAndStick: scrollTop never stuck — last metrics ${JSON.stringify(metrics)} (mode=${String(position)})`,
      );
    }
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
}
