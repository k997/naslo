/*
 * 登出腿(naslo-zy54;POST /api/v1/logout,internal/api/logout.go):
 * 桌面顶栏用户菜单 → 登出 → 断言落 login。
 *
 * 账本纪律(为什么不用共享 storageState 会话):logout 在服务端吊销
 * 所用会话——若登出 globalSetup 落盘的共享会话,同 run 的其他用例拿
 * 同一 token 逐字 401(naslo-bnw/naslo-o878 的账本互杀先例)。本腿
 * 自建自毁:空 storageState → UI 密码登录(global-setup 向导落定的
 * root 口令;成功登录「成功清账」——auth.go RecordSuccess 有钉测,
 * 不给限流账本记失败)→ 桌面 → 用户菜单 → 登出。被吊销的是本腿
 * 刚签的会话,共享账本零残留;多出来的那一行会话在腿内即被撤销,
 * 无用例断言会话清单(全 e2e grep 无此断言)。
 *
 * 断言绑 data-testid。「落 login」钉两层:
 *   1. 204 → 全局 401 事件(client.ts raise401Event)→ 路由拆桌面
 *      落 login——单测 userMenu.test.ts / router.test.ts 已钉的同一
 *      机制,这里钉真浏览器面( Zag 面板真开合、真 fetch、真事件)。
 *   2. reload 后仍落 login:204 已过期双 cookie 且服务端已吊销
 *      (logout.go:幂等/写后必观察,撤销未发生绝不答 204),匿名探针
 *      答 401——会话真死,不是纯客户端拆页。
 */
import { expect, test } from "@playwright/test";
import { E2E_PASSWORD } from "./global-setup.ts";

test.use({ storageState: { cookies: [], origins: [] } });

test("naslo-zy54: signing out from the top-bar user menu lands on login, and stays there after a reload", async ({
  page,
}) => {
  // 自建会话:bootstrap 管理员的 loginName 固定 "admin"
  // (internal/domain/identity/auth/store.go:359-360),密码是
  // global-setup 走向导时落定的 root 口令。
  await page.goto("/login");
  await expect(page.getByTestId("login-page")).toBeVisible();
  await page.getByTestId("login-name-input").fill("admin");
  await page.getByTestId("login-password-input").fill(E2E_PASSWORD);
  await page.getByTestId("login-submit").click();

  // 成功登录 → probe → desktop 全链。password-login.spec.ts 把成功腿
  // 裁决出 e2e 是因为它没有自己的被测行为;这里登录是登出的前置,
  // 被测行为是登出本身。
  await expect(page.getByTestId("desktop")).toBeVisible({ timeout: 15_000 });

  // 顶栏用户菜单:真开合 Zag 面板,再点唯一动作。
  await page.getByTestId("usermenu-button").click();
  await expect(page.getByTestId("usermenu-panel")).toBeVisible();
  await page.getByTestId("usermenu-logout").click();

  // 204 → 全局 401 事件 → 路由拆桌面落 login;桌面节点被整体拆除。
  await expect(page.getByTestId("login-page")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId("desktop")).toHaveCount(0);

  // 会话真死:reload 后匿名探针答 401,仍落 login。
  await page.reload();
  await expect(page.getByTestId("login-page")).toBeVisible({ timeout: 15_000 });
});
