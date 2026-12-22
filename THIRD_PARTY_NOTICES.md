# Third-Party Source Notices

本仓吸收(仿写/重写/提取)的第三方宽松许可源码登记。每条注明来源仓库、
钉定 commit、吸收内容与去向文件,以及保留声明与修改点;原始许可在来源
仓库 LICENSE 文件中,本仓持有的衍生实现按原许可条款继续提供。

## beszel (MIT License, Copyright (c) 2024 henrygd)

- 来源:https://github.com/henrygd/beszel — 参考克隆钉在 commit
  `bb23f99`(不进本仓树;调研背景见
  docs/research/third-party-reuse-evaluation.md §3.2/§4/§8)。
- 吸收内容与去向:
  - `agent/fans.go`(MIT,133 行,零依赖)的 hwmon 风扇发现与读取
    语义:`fan*_input` 发现、name/label 关联、applesmc `device/`
    回退、发现结果缓存——仿写进
    `internal/domain/system/fans.go`(naslo-04ke)。缺席=NULL、
    逐传感器忽略非数值读数、0 RPM 保留为读数,沿本仓 metrics 纪律
    重写。
  - `agent/network.go`(:159-205 逐 NIC 差分求和、:215-227 伪重置
    阈值、:235-260 虚拟接口前缀过滤)的差分数学——吸收进
    `internal/domain/system/netio.go`(naslo-lo8q)。/proc/net/dev
    解析为本仓独立裸读实现,缺席=NULL/伪重置清基线语义按本仓纪律
    重写。
  - `agent/disk.go`(:688-827 差分数学——32 位毫秒计数回绕
    ioTimeDelta、>50_000 MiB/s 伪重置;:472-536 挂载点→I/O 设备
    映射三策略)——吸收进 `internal/domain/system/diskio.go`
    (naslo-akwn)。/proc/diskstats 与 /proc/self/mounts 解析为本仓
    独立裸读实现(不引入 gopsutil),await 无操作 = nil、缺席不落
    0 语义按本仓纪律重写。
  - `internal/alerts/notification_client.go`(:22-41 校验客户端构建
    ——Dialer.Control 拨号期复核、显式禁代理;:43-53 目的核验;
    :138-150 isInternalIP 高危段清单含 CGNAT 100.64/10)的出站反
    SSRF 模式——仿写进 `internal/platform/webhook/destination.go`
    (naslo-qsd3)。与源差异:beszel 只在拨号期 Control 复核,本仓另加
    Send 期拨号前对端点主机全部 A/AAAA 记录的逐个预核(混合记录任一
    命中即拒)与解析失败拒绝(不 fail-open);高危段清单在 beszel 之外
    显式补 IPv4 广播(255.255.255.255)与带 zone 的 IPv6;拒绝语义按
    本仓纪律重写为 errs typed 拒绝(SCHEMA_INVALID)+ notify
    PermanentSendFailure duck 类型(终态不重试)。纯 stdlib,零新依赖。
- 未 vendor、未 link、未逐行翻译:beszel 代码只作行为证据,实现按
  本仓 seam/fixture/缺席语义独立重写(AGENTS.md 第三方参考纪律)。

## filebrowser (Apache License 2.0, Copyright 2018 File Browser contributors)

- 来源:https://github.com/gtsteffaniak/filebrowser — 参考克隆钉在
  commit `4bf1ba312ad0b78fa1c72639988cb3661a6494c2`(不进本仓树;调研
  背景见 docs/research/third-party-reuse-evaluation.md §3.3/§8-E2)。
- 吸收内容与去向:`backend/internal/archiveencoding/zip.go`(Apache-2.0)
  **提取**进 `internal/platform/zipname/zip.go`,测试
  `backend/internal/archiveencoding/zip_test.go` 随包移植进
  `internal/platform/zipname/zip_test.go`(naslo-k57p)。
- 保留与修改(Apache-2.0 §4 义务):提取文件保留来源声明(文件头
  注明上游文件、版权与许可;上游原文件无逐行版权头,仓库级归属为
  LICENSE 的 "Copyright 2018 File Browser contributors");相对上游的
  修改限于——包名 `archiveencoding` → `zipname` 并落位
  `internal/platform/zipname`;新增 `DecodeName`/`Supported`
  (files 域 extract.go 两段式预检/落地共用的单条目解码面);检测/
  计分/预览/解码逻辑与注释与上游逐字一致。
- 接入位置:`internal/domain/files/extract.go` zip 面(仅 zip;tar 不接)
  名字清洗之前作编码建议层——建议只影响解码方式,无建议时原文字节
  逐字通过;清洗/预算/拒绝纪律不在检测层手里。
- 依赖:该提取引入 `golang.org/x/text`(BSD-3-Clause,Go Authors)
  为直接依赖,版本钉 v0.43.0(依赖图内既有版本,indirect→direct
  提升;import 面与验收门见 docs/audit/golang-x-text-evaluation.md
  §6,naslo-89ju 裁决采纳)。

## WhiteSur Icon Theme artwork (GPL-3.0)

- 来源:https://github.com/vinceliuice/WhiteSur-icon-theme。用户提供的
  候选 SVG 来自 `web/visual-review/icon-candidates/whitesur/`;候选包未记录
  上游 commit。候选文件与 SHA-256 见
  `web/src/assets/app-icons/whitesur/README.md`。
- GPL-3.0 候选保留在 Web 源码和静态产物中供视觉复核，本轮桌面不再激活
  混合 WhiteSur 与 NASlo 图形的映射；应用图标统一使用 `appIcons.ts` 中的
  NASlo 原创组合。Finder、App Store、QuickTime、Banshee 等产品标识没有采用。
- 完整 GPL-3.0 文本随 Web 静态产物提供于
  `/licenses/whitesur-GPL-3.0.txt`。

## fclones (MIT License, Copyright (c) 2021-2025 Piotr Kołaczkowski)

- 来源:https://github.com/pkolaczk/fclones — **外部二进制运行时依赖**
  (不 vendor、不吸收源码、不 fork;与上条「仿写吸收」类目不同:本仓
  零行代码进入,仅在部署中可选携带其发布的二进制)。
- 使用方式(naslo-8youc,裁决 naslo-0eo84):重复文件查找的优先计算
  引擎。装配层探测(DetectFclones:contentd 可执行相邻目录 + PATH)后
  以受控 spawn 调用 `fclones group`(固定参数白名单:`-f json
  --hash-fn sha256 --threads default:4` + 保留段 exclude 恒注入 +
  授权后的宿主根路径;无 shell;contentd 非特权身份运行),解析其 JSON
  报告(词形 0.35.0 实测钉死,竖切钉测配真实二进制)。缺席 = 内置
  Go 扫描引擎照常服务(分发软依赖);探测到但预检失败 = 构造期 typed
  拒绝(不静默回退)。
- 许可合规:MIT;二进制随部署分发时,其 LICENSE 与本声明随部署材料
  交付。本仓不修改、不重分发其源码。
