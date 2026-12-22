# naslo web

Web Desktop skeleton (issue `naslo-53j.1`, 架构 §11.1)。技术选型：Vite + TypeScript（全严格：`strict`、`noUncheckedIndexedAccess`、`exactOptionalPropertyTypes` 等）+ TanStack Query core（`@tanstack/query-core`，无 React 绑定层）+ zustand vanilla（框架无关 store）。TanStack Router 的 file-based 路由层留给 naslo-53j.2 桌面壳；当前路由是 `src/router.ts` 的探测驱动路由（探测 `GET /api/v1/setup` 决定 login/wizard/desktop，`src/main.ts` 只是入口）。

## 构建（进 go:embed）

```bash
cd web
npm ci          # 依赖锁定在 package-lock.json
npm run build   # tsc --noEmit（全严格类型检查）+ vite build
```

- 构建产物输出到 `../internal/web/dist`（见 `vite.config.ts` 的 `build.outDir`），由 `internal/web/embed.go` 的 `//go:embed all:dist` 嵌入。`Dist()` 返回可直接交给 `http.FS` 的文件系统。
- `internal/web/dist` 作为构建产物**入库**：仓库里保留最小骨架占位，保证 `go build ./...` 不依赖 Node 工具链；`npm run build` 后应提交刷新后的 dist。
- `go test ./internal/web/` 钉住嵌入契约：`dist/index.html` 存在且其引用的 `/assets/*` 全部在嵌入树内（防止 outDir 漂移）。

## 开发

```bash
cd web
npm run dev     # vite dev server，/api 代理到 http://127.0.0.1:8080（nasd）
```

## 测试

```bash
cd web
npm test        # vitest run（jsdom）
```

每轮 `npm test` 同时将测试名、失败信息及统计写入 `test-artifacts/vitest-<时间戳>-<PID>.json`，未处理错误另存同名前缀的 `-errors.json`，连续运行不会覆盖前轮记录。该目录不入库；CI 无论测试成功或失败都会上传为 `web-vitest-results` 工件，保留 14 天。

- `src/api/client.test.ts` — **wire-pin 单测**：CSRF 双提交（cookie `naslo_csrf` ↔ 头 `X-CSRF-Token`，仅 unsafe method）、错误信封 `{"error":{code,message,details}}` 逐字段解码、22 个错误码→HTTP 状态表（对齐 `internal/errs/errs.go`）、`Idempotency-Key` 自动生成/钉入、`If-Match` 原样透传、401 订阅式事件钩子、`requestRaw` 逃生口。后端 wire 漂移时这些断言变红。
- `src/pages/login.test.ts` — 登录页语言切换测试：断言绑 `data-testid`，期望文案取自 i18n catalog（切语言不碎测试；e2e 同理，见 issue 纪律）。

## 约定

- **API client 单一边界**：所有出网请求必须过 `src/api/client.ts` 的 `request`/`requestRaw`（`src/api/*.ts` 只做路径与 DTO 组合）。UI 不拼 fetch。
- **主题**：design tokens 在 `src/styles/tokens.css`（单文件 CSS custom properties，light/dark 两套，`:root[data-theme=…]` 选择器）；切换只经 `src/theme.ts`，无系统跟随。
- **i18n**：`src/i18n.ts`，en/zh 双 catalog，key 级类型约束；UI 文案一律过 catalog，测试绑 `data-testid` 不绑文案。
- node_modules 不入库（`web/.gitignore`）。
