/*
 * 密码登录腿(naslo-3oc;POST /api/v1/login,internal/api/auth.go)。
 *
 * e2e 范围裁决(票面):harness 的 bootstrap token 是一次性的且
 * globalSetup 已把它消费成「会话已建立 + 向导 completed」(见
 * e2e/global-setup.ts),不存在 bootstrap 前的干净状态;不起第二个
 * harness。因此本文件只覆盖两条不依赖该状态的腿:
 *
 *   1. 无会话(storageState 显式清空)→ /login 显密码登录主表单、
 *      bootstrap 入口整段缺席;错误密码 → 401 信封逐字就地呈现,页面
 *      不崩、可重试。
 *   2. 已建立会话(config 默认 storageState)→ /login 仍显密码登录
 *      主表单(daily path),bootstrap 入口保持缺席。
 *
 * Bootstrap 入口缺席裁决(naslo-fwob 收尾,084fb7b):wizard-first 路由
 * 接管了未初始化态,登录页只会出现在「已初始化或状态未知」——探测
 * (GET /api/v1/setup/public-state,匿名面)明确回答 initialized 时,
 * 整段 bootstrap 入口摘除(已初始化的机器上 bootstrap 早被 PENDING-only
 * 门拒绝,入口是死按钮);探测不可读不作证据,入口保留作逃生门。本
 * harness 的盒子恒已初始化(global-setup 走完向导),因此这里钉的是
 * 「已初始化 → 入口缺席」的产品现状;披露展开/收起的机械行为与
 * 「未初始化 → 入口保留」由组件单测钉住(web/src/pages/login.test.ts)。
 * 本文件早期的「toggle 可见 / 点击展开」断言写于 naslo-3oc(727f013),
 * 先于 naslo-fwob 的摘除行为,按产品现状修断言,不是产品回归。
 *
 * 断言纪律:绑 data-testid;错误信封断言的是服务端逐字 wire 事实
 * (UNAUTHORIZED + "login: invalid credentials",反枚举固定信封),
 * 不是本地化文案。成功登录 → probe → desktop 的全链(以及限流 503
 * 阶梯、bootstrap→密码登录全链)留给 VM/manual 腿:在本 harness 里
 * 跑成功密码登录会给共享的限流账本记账、并再签一个会话,污染后续
 * 用例——单测已钉 503+retryAfterSeconds 呈现与 onAuthenticated 链。
 *
 * 确定性说明:本文件的单条错误密码尝试发生在全新 harness 上
 * (playwright.config webServer 每次 rm -rf .e2e-data,限流账本清零)
 * 必答 401;唯一例外是复用一个刚被密码登录失败打过的运行中 harness
 * (reuseExistingServer 开发场景),那时首答可能是 503 退避——那是
 * 限流面在如实工作,不是本腿的 flaky。
 */
import { expect, test } from "@playwright/test";

test.describe("password login — no session (daily path)", () => {
  // 显式空 storageState:覆盖「无会话到达 /login」的日常路径,而不是
  // 搭 globalSetup 会话的便车。
  test.use({ storageState: { cookies: [], origins: [] } });

  test("wrong password answers the verbatim 401 envelope in place, no crash", async ({ page }) => {
    await page.goto("/login");
    await expect(page.getByTestId("login-page")).toBeVisible();

    // 双模式裁决(naslo-3oc)+ 首装入口收口(naslo-fwob):密码登录是
    // 主表单;本 harness 盒子已初始化,bootstrap 入口整段缺席(探测在
    // 飞行中时元素可能短暂在场,toHaveCount 自动重试到摘除落地)。
    await expect(page.getByTestId("login-form")).toBeVisible();
    await expect(page.getByTestId("login-bootstrap-section")).toHaveCount(0);
    await expect(page.getByTestId("login-bootstrap-toggle")).toHaveCount(0);

    // bootstrap 管理员的 loginName 固定 "admin"
    // (internal/domain/identity/auth/store.go:359-360);反枚举裁决下
    // 未知名与错密码同信封,这里用真实形状的错密码腿。
    await page.getByTestId("login-name-input").fill("admin");
    await page.getByTestId("login-password-input").fill("definitely-not-the-e2e-password");
    await page.getByTestId("login-submit").click();

    const refusal = page.getByTestId("login-error");
    await expect(refusal).toBeVisible();
    await expect(refusal).toContainText("UNAUTHORIZED");
    await expect(refusal).toContainText("login: invalid credentials");

    // 页面未崩:表单仍在、成功框未现、bootstrap 入口仍缺席。
    await expect(page.getByTestId("login-form")).toBeVisible();
    await expect(page.getByTestId("login-success")).toBeHidden();
    await expect(page.getByTestId("login-bootstrap-section")).toHaveCount(0);
  });
});

test.describe("password login — established session (storageState)", () => {
  test("/login presents the password form as primary with the bootstrap entry absent", async ({ page }) => {
    await page.goto("/login");
    await expect(page.getByTestId("login-page")).toBeVisible();
    await expect(page.getByTestId("login-form")).toBeVisible();
    await expect(page.getByTestId("login-name-input")).toBeVisible();
    await expect(page.getByTestId("login-password-input")).toBeVisible();
    await expect(page.getByTestId("login-submit")).toBeVisible();
    await expect(page.getByTestId("login-bootstrap-section")).toHaveCount(0);
    await expect(page.getByTestId("login-bootstrap-toggle")).toHaveCount(0);
  });

  test("the first-install bootstrap entry stays absent on an initialized box (naslo-fwob)", async ({ page }) => {
    // 本 harness 的盒子恒已初始化(global-setup 走完向导):public-state
    // 探测回答 initialized → 整段 bootstrap 入口(含披露 toggle)摘除。
    // 「未初始化 → 入口保留 + 披露展开/收起」的机械行为由组件单测钉住
    // (web/src/pages/login.test.ts),本 harness 无 bootstrap 前的干净
    // 状态(文件头裁决),e2e 只钉已初始化世界的缺席契约。
    await page.goto("/login");
    await expect(page.getByTestId("login-page")).toBeVisible();
    await expect(page.getByTestId("login-bootstrap-toggle")).toHaveCount(0);
    await expect(page.getByTestId("login-bootstrap-form")).toHaveCount(0);
    await expect(page.getByTestId("login-bootstrap-section")).toHaveCount(0);
    await expect(page.getByTestId("login-form")).toBeVisible();
  });
});
