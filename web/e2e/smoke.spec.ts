/*
 * 冒烟竖切(naslo-53j.3 B 流,集成阶段收紧)——绑定稳定事实:登录页与
 * 桌面的 data-testid 契约、harness 启动事实、healthz。
 *
 * 会话语义(globalSetup 后,见 e2e/global-setup.ts):所有用例以已建立
 * 管理员会话启动(storageState),向导已 completed——打开 "/" 应直接进
 * 桌面;/login 直达登录页(路由挂载点)。
 */
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "@playwright/test";
import { desktopInstance } from "./instances.ts";

test("healthz answers ok", async ({ request }) => {
  const res = await request.get("/healthz");
  expect(res.status()).toBe(200);
  expect(await res.json()).toEqual({ status: "ok" });
});

test("established session lands on the desktop; /login renders the sign-in page", async ({ page }) => {
  const info: { listening: string; bootstrapToken: string } = JSON.parse(
    readFileSync(join(desktopInstance.data, "harness.json"), "utf8"),
  );
  if (!/^[0-9a-f]{64}$/.test(info.bootstrapToken)) {
    throw new Error(`harness.json bootstrapToken shape wrong: ${info.bootstrapToken}`);
  }

  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();

  await page.goto("/login");
  await expect(page.getByTestId("login-page")).toBeVisible();
});
