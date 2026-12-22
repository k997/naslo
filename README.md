# naslo

naslo 是一个自托管 NAS 系统项目,采用两进程形态:**Content Core（`contentd`，必装）**提供身份会话、文件、同步、备份保护、通知与统一 Web,以及与 Jellyfin(影音)、Immich(相册)的深度集成;**NAS Manager（`nas-manager`，可选）**负责实例部署、系统管理等管理域能力。两进程各自持有独立控制库,只经经过身份验证的窄接口协调。

> 项目处于活跃开发阶段,尚不提供成品安装镜像;当前面向能自行构建的开发者与极客,欢迎以源码方式试用并反馈。

## 产品原则

- 先问"用户最终看到什么",再决定底层如何实现;不把 Linux 底层技术对象自动提升为产品一等概念。
- 把已有 Linux 和不同后端整合成完整、易用的家庭 NAS 产品,但不通过夺走高级用户对底层系统的控制权来获得整合度。
- 任何新增核心抽象都必须能指出它解决了哪一条已确认需求;"以后可能需要""更通用"默认不引入。

## 许可证与第三方边界

naslo 以 [GNU AGPL-3.0](LICENSE) 发布。与 Jellyfin、Immich 的集成只经由两者的公开 API/协议完成,不复制、不 vendor、不 fork 其任何代码;用户数据始终归属各自后端语义。

## 从源码构建

前置要求:**Go 1.27**、**Node 24 + npm 11**;Docker 与 Playwright 浏览器仅跑测试需要。

```bash
# 1. Web 前端(构建产物经 go:embed 打进 contentd,统一托管)
cd web
npm ci
npm run build        # tsc + vite build + manager 懒加载门,产物写入 ../internal/web/dist

# 2. 后端(Makefile 顶部钉死 CGO_ENABLED=0,与部署形态一致)
cd ..
make build           # 产物在 bin/:contentd、nas-manager、nas-helper、nas-recovery(+测试 harness nasd-e2e)
```

## 首次启动

两个服务都只接受 loopback 明文监听;对外暴露应由反向代理/防火墙按你的部署设计决定,naslo 自身不提供绕过路径。

```bash
# Content Core(必装)
./bin/contentd serve -addr 127.0.0.1:8091 -data-dir ./data/content
# 首次启动会创建数据目录并铸造一次性 bootstrap token:记下启动日志指向的
# bootstrap token 文件路径,读取其中 64 字符令牌,浏览器打开
# http://127.0.0.1:8091 完成管理员初始化。

# 可选:NAS Manager(管理域;与 Core 成对配置服务令牌,只配一半即启动拒绝)
NASLO_MANAGER_TOKEN=$(openssl rand -hex 32) ./bin/nas-manager serve \
  -addr 127.0.0.1:8092 -core-url http://127.0.0.1:8091 -data-dir ./data/manager
# 并以 -manager-url http://127.0.0.1:8092 与同名 NASLO_MANAGER_TOKEN 环境变量启动 contentd。
```

`contentd serve` 的其余能力面全部"缺省 = 能力诚实缺席":备份(`-backup-repository` + `NASLO_RESTIC_PASSWORD` 等 env)、Passkey(`-webauthn-rpid`/`-webauthn-origins` 必须成对)、通知渠道(`-notify-smtp-*`/`-notify-webhook-endpoint` 等)。完整清单见 `./bin/contentd serve -h`。

## 运行测试

```bash
go test -timeout 45m ./...        # 默认 lane;含 syncsftp/jellyfin 等真容器竖切腿(需要 Docker)
make test-race                    # race lane;约 85 分钟,对负载敏感,建议独占运行
cd web && npm test                # Web 单元测试(vitest)
cd web && npm run e2e             # 端到端(真后端 harness;需要 Docker 与 Playwright 浏览器)
```

需要真实宿主行为(挂载/systemd/特权动作)的集成测试位于 `tests/vm/`,需要 KVM 宿主准备,见该目录 README。

## 文档

- [架构设计与解决方案](docs/architecture.md) — 总体架构的唯一裁决入口
- [集成应用专题](docs/integrated-apps/README.md) — Jellyfin/Immich 集成的完整契约
- [naslo API OpenAPI 3.1 规格](docs/api/openapi.yaml) — 全路由面契约,Web/Mobile/脚本共用的单一出处

## 代码结构

| 目录 | 内容 |
|---|---|
| `cmd/` | 进程入口:`contentd`、`nas-manager`、`nas-helper`、`nas-recovery`;`nasd-e2e` 为端到端测试 harness |
| `internal/` | 全部实现:领域层(`internal/domain/...`)、API 面、Provider、平台能力 |
| `web/` | 统一 Web 前端(单构建产物,Manager 面懒加载隔离) |
| `internal/sqlite/` | 控制库 schema/查询(sqlc 生成,`make gen-check` 防漂移) |
| `tests/vm/` | KVM 集成测试环境 |
