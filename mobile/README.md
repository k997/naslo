# naslo_mobile — Naslo 移动客户端(naslo-awk)

Flutter 骨架(iOS/Android,不建桌面/web 目标)。API 交互代码由
`docs/api/openapi.yaml` 经 openapi-generator(dart)自动生成;生成内核外包
手写薄传输层与平台缝。范围与验收见 beads 票 `naslo-awk`。

## 结构

```
mobile/
├── nasd_api/            # 生成 Dart 客户端(入库工件,禁止手编)
├── tools/               # 再生成流水线(generator config + 缺口登记)
├── lib/
│   ├── main.dart        # 组合根:唯一实例化平台插件的位置
│   ├── naslo_app.dart   # MaterialApp 壳 + 依赖容器(手工 DI)
│   ├── src/
│   │   ├── api/         # 缝②:cookie jar / 传输(CSRF·Idempotency)/
│   │   │                #   错误信封解码 / 401 事件缝 / 生成客户端门面
│   │   ├── nas/         # 缝③:多 NAS 注册表 + 每实例会话工厂(隔离边界)
│   │   ├── secure/      # 缝④:SecureStore 接口(Keychain/Keystore 实现 +
│   │   │                #   仅测试用内存实现)+ 凭据 vault(唯一秘密租户)
│   │   ├── bio/         # 缝⑤:生物识别本机解锁(只解锁本机凭据)
│   │   ├── lan/         # 缝⑥:LAN 候选发现(不建立信任,手动添加始终可用)
│   │   ├── platform/    # 平台粘合(shared_prefs 注册表存储 / 每实例缓存与
│   │   │                #   文档目录 / push 登记与点击意图的 prefs 存储 /
│   │   │                #   Files 平台缝 pick/capture/present/drain+ack)
│   │   ├── push/        # T7(naslo-0t4.5.8):push-devices 登记/注销协调器
│   │   │                #   (写后必观察)、平台令牌缝、点击意图+重鉴权门
│   │   │                #   解析器、通知面内容卫生清单
│   │   ├── apps/        # T8(naslo-0t4.5.9):应用列表/详情 store(启停
│   │   │                #   三态回执、409 双事实重观察、有界日志)
│   │   ├── photos/      # T5(naslo-0t4.5.6):照片备份持久队列(每实例
│   │   │                #   文档目录索引)、队列驱动(跨进程续传腿)、
│   │   │                #   相册源缝与后台/节电如实探针(shipped 均未绑定)
│   │   └── files/       # T4(naslo-0t4.5.4):wire 常量与显示/线路路径、
│   │   │                #   上传五步编排(服务端 frontier 唯一进度权威)、
│   │   │                #   Range 窗口下载、离线保留存储(每实例文档目录)、
│   │   │                #   传输看板、incoming-file 缝(Share-to-NAS 落点)
│   └── ui/              # ⑦:A1 登录/TOTP、logout、account/sessions 闭环 UI
│       ├── apps/        # T8:应用列表/详情屏(安全子集注记、启停、日志)
│       ├── photos/      # T5:照片备份屏(三如实事实卡、选择 sheet、队列行)
│       └── files/       # T4:Files 浏览/详情/传输/离线屏(拒绝逐字呈现)
└── test/                # 缝层钉测 + 闭环 widget 测试 + 真机 nasd e2e(门控)
```

## 生成流水线(再生成纪律)

- 生成器:openapi-generator-cli **7.26.0**,版本唯一钉在
  `openapitools.json`;jar 由脚本按钉取自 Maven Central 到 `.generator/`
  (git 忽略,不入库)。
- **产物入库**:`mobile/nasd_api/` 全部提交;手工编辑无意义——下次再生成
  无声覆盖。
- **唯一入口**:`make mobile-api-generate`(即
  `tools/regenerate_client.sh`)。流程:对 spec 原文严格校验 → 错误集与
  `tools/known-spec-gaps.txt` 登记项逐字相等才放行(否则中止;新悬空引用/
  漂移必须上游修或显式登记,禁止 `--skip-validate-spec` fail-open)→ 已知
  缺口只在**临时副本**上补占位 → 严格生成 → 剪除脚手架 → 原子替换
  `nasd_api/` → `pub get` 刷锁。
- 再生成是刻意的代码变更:diff 审查 + `make mobile-check` 全量复验后随票
  提交。
- `test/generated_client_drift_test.dart` 是漂移绊线:spec 的
  ApiErrorCode 词表↔生成枚举 1:1、A1 消费面路径存在性、传输层 wire 常量
  钉。红了 = 重新生成或修上游,不许手编。

## 自检

```bash
make mobile-analyze   # flutter analyze,要求 0 issue
make mobile-test      # flutter test 全量(缝层钉测 + 闭环 widget 测试)
```

`test/e2e_nasd_test.dart` 对**真实 nasd** 跑 A1 登录闭环
(bootstrap → TOTP 绑定 → 登出 → 密码登录 401 second factor → 密码+TOTP
登录 → 会话列表 → 跨会话撤销 → 登出),未设环境变量时诚实跳过:

```bash
go build -o /tmp/nasd-e2e ./cmd/nasd
/tmp/nasd-e2e serve -addr 127.0.0.1:18090 -data-dir /tmp/nasd-e2e-data &
cd mobile && \
  NASD_E2E_BASE_URL=http://127.0.0.1:18090 \
  NASD_E2E_DATA_DIR=/tmp/nasd-e2e-data \
  flutter test test/e2e_nasd_test.dart
```

(bootstrap token 从 `<data-dir>/principals.json` 读取;首启 15 分钟窗口内
先跑 e2e。)

## 秘密纪律

- 会话 cookie 快照是本客户端的凭据,唯一租户是 `NasCredentialVault`
  → `flutter_secure_storage`(iOS Keychain / Android Keystore)。
- 注册表(普通 prefs)按构造只含非秘密元数据;测试钉住普通存储永远见不到
  cookie 材料。
- 生物识别只是本机解锁(解开 vault),不替代服务端认证。
- T4 补充:文件本体(下载副本、离线保留 blob、浏览快照索引)是文件不是
  凭据,落每实例的 app 文档目录(`<docs>/naslo/<instanceId>/`);objectToken
  是服务端签发的**观察**(TTL 10 分钟),随索引持久化但永远不当授权用——
  任何离线后的动作先走在线 re-stat。

## T4(naslo-0t4.5.4)产品边界

- **浏览**:files/list 游标原样回传;任何 410(RESCAN_REQUIRED /
  OBJECT_TOKEN_EXPIRED / OBJECT_GONE / OBJECT_DRIFTED)= 本地页失效,唯一
  合法动作是从头重列(每次交互一次;再现则逐字呈现)。typed 拒绝按
  `服务器拒绝 CODE — message` 逐字渲染,不翻译不改写。
- **上传**:五步编排(digest→create→chunk\*→commit→UNCERTAIN 结算)。进度
  只认服务端 frontier(chunk 回执/GET 会话),从不做客户端算术;
  CHUNK_OFFSET_CONFLICT 每腿最多一次「重读权威再续传」,二次冲突 typed
  失败,永不盲重试;commit 503 OPERATION_UNCERTAIN 是一等呈现(GET 重读为
  权威),裁决 CONFIRM/ABANDON 是用户动作,绝不重发 commit、绝不渲染成
  成功。TARGET_OCCUPIED 逐字呈现,本地文件原样保留。
- **下载**:stat→read 观察链 + 单段 Range 窗口(8 MiB,206/Content-Range);
  流式落盘,不整载内存;失败保留 .part 并报告 bytesDone(续传锚点),续传
  是调用方决定。目标位置是系统缝:app 文档目录
  `<docs>/naslo/<instanceId>/downloads/`。
- **离线保留**(诚实边界):可离线看 = 用户显式保留的文件副本 + 浏览过的
  目录快照(渲染必带「离线缓存(采集于 …)」过期横幅,绝不冒充新鲜);
  必须在线 = 快照之外的新列举、stat、read、preview、上传。离线冲突
  (刷新 re-stat 得 410/404)= 本地副本保留 + 用户选择(用服务器版本替换 /
  保留本地副本 / 取消保留),没有任何路径静默覆盖或删除本地副本;「取消
  保留」只删本机副本,永不触服务器对象。
- **Share-to-NAS / Camera→Shared Folder**:`IncomingFiles` 缝(本地文件
  路径+显示名进入上传流,目标目录由用户选)。缝下游(目标确认→五步上传→
  typed 呈现)全真实现并回环钉测;生产绑定见真机腿清单。没有持久的上传
  队列——那是 T5 照片队列的范围。

## T6(naslo-0t4.5.7)产品边界

- **状态首页**:概览页 = GET /api/v1/status 只读快照(CPU/内存/温度/
  UPS/notes,缺席字段保持缺席,绝不造零值)+ 会话/NAS 行。入口:通知、
  任务中心、备份(只读)、同步(T2 读面)。
- **前台 SSE**(T6 竖切,真机腿归 T7):`src/events/sse_client.dart`
  按 internal/events/sse.go 逐字消费(hello/files.changed/resync 帧、
  Last-Event-ID 续传、指数退避重连 1s→30s 封顶、hello 到达即重置);
  401 拒绝走与 guard() 同一条 authz-epoch 缝并停止重试;OBSERVATION_STALE
  丢游标重连。**前台运行时才连**:WidgetsBindingObserver 在 resumed 启动、
  其余状态停止,后台行为不承诺。断开是一等可见状态(状态卡 chip 逐字
  呈现+手动刷新按钮)——验收「SSE 断开后可刷新」落在读面,不落在流。
- **站内通知是唯一事实源**:通知列表/未读数/已读只来自
  GET /notifications、GET /unread-count、POST {uid}/read(写后必重读,
  幂等重放同答);SSE 事件只触发重读,永不制造/改写本地行
  (StatusBundle 把帧扇出为刷新提示,web/src/api/sse.ts 同纪律)。
- **Task Center**:Operation 列表/单查/取消按服务端回执逐字
  (六态词汇不折叠,errorMessage 逐字)。取消每逻辑动作钉一个
  Idempotency-Key,传输失败同键重试一次(账本重放=可证明恢复);两次
  传输失败 = UNCERTAIN(提示观察,绝不渲染成功/失败);typed 拒绝
  (DEPENDENCY_BLOCKED 终态拒绝等)逐字呈现且不再重试;200 回执若仍是
  running 就如实显示 running(终态以服务端为准)。本部署 SSE 流只投递
  files topic(events.go 覆写 topics=files,登记 known-spec-gaps),故
  终态观察走轮询:仅在任务中心打开且存在非终态行时计时,全终态自停。
- **Backup 只读**:GET /backup/tasks 逐字渲染,schedule/retention 是
  服务端 canonical 单行 JSON 原样显示,不发明解析器、不发明写动词
  (备份创建/修改在 Web)。
- **Sync 列表**:GET /sync/jobs(T2 读面)游标逐字续页,只列不造
  (authoring/rebaseline/冲突解决不在 T6)。
- **i18n**:zh/en 双 arb(supportedLocales 增 en);typed 拒因与 wire
  词汇(state/severity/kind 词)逐字不翻译。

## T7(naslo-0t4.5.8)产品边界

- **Push 设备登记/注销**(契约:`internal/api/push_devices.go` 逐字):
  POST /api/v1/push-devices `{token,label}`(201,同 token 重登记=所有权
  转移)、GET(本主体登记顺序)、DELETE `/{id}`(204;未知与越权同为
  404)。**注销即撤销关联**(验收一):服务端从存活行解析推送路由,行
  删除即不再向该设备投递;客户端不信任 204 本身——注销后重读列表,
  行消失才清本地记录,「204 但行仍在」= typed UNCERTAIN 且记录保留
  (写后必观察)。多 NAS 隔离:协调器按会话生存、本地记录按 instance id
  键控、调用骑该实例 cookie jar。登出/移除 NAS 时先(趁会话还活着)
  尽力注销,失败如实提示且服务端行与本地记录都保留。本地记录是
  `{deviceId, token, label}` 落普通存储——token 是设备标识非凭据
  (§11.3,服务端自助面完整回显),记录形状钉测无 cookie 材料位置。
- **平台令牌缝**:`DeviceTokenSource` 已绑定 `firebase_messaging`。登记
  动作先请求 Android 13+/iOS 通知权限，再取本机新鲜 token；拒绝权限、
  Firebase 配置不完整、APNs 尚未就绪或没有 token 均 typed 拒绝，零 NAS
  登记调用。查看/注销不要求通知权限。每次重登记重新取 token，所有权
  转移仍由 NAS 的 POST + GET 读回确认，不自动跨账户登记。
- **推送内容卫生**(验收二):一切未经认证可见的面(OS 通知/锁屏/
  通知栏)只准携带通用文案+不透明路由 id,唯一入口
  `src/push/push_content_policy.dart`。钉死清单(三类):
  1. **凭据材料**——naslo_session/naslo_csrf、Authorization/Set-Cookie/
     Cookie 头、Bearer 形状;
  2. **服务端观察令牌**——`tok:<path>:<gen>`(files wire);
  3. **文件路径与文件名**——已知扩展名(.jpg/.pdf/.zip/…)或 NAS 绝对
     路径前缀(/data、/mnt、/volumeN、…)。
  payload 白名单 = uid/kind/severity/title/body 五键(未来中继的线上
  契约,客户端钉住防漂移);subjectRef(可能是路径)、lastError(服务
  端内部细节)结构性不进 OS 通知草稿;命中清单的文案坍缩为通用兜底
  文案,通知照达、内容不出。**应用内认证态的事实源列表渲染不受此约束**
  (uty.6 逐字呈现纪律不变)。
- **点击通知→重鉴权→读详情**(验收三):点击意图只有
  `{instanceId, notificationUid}`——**不带 URL**(目标地址一律从用户
  配置的注册表解析,payload 带地址=冷启动注入向量)、不带内容。重鉴权
  复用既有链:注册表项 → 生物识别门 → vault 再水化 → sessionAlive
  探活(全部发往该实例配置的 baseUrl)。`PendingTapResolver` 是「未鉴
  权不预取」的唯一执法点:先探活,401 ⇒ typed 拒绝且 **零
  /notifications 调用**(wire log 钉测);已鉴权才读事实源(有界翻页
  ≤5 页),found/notListed 消费意图,拒绝/UNCERTAIN 保留意图待下次。
  冷启动路由在应用根装配(意图指向已移除 NAS ⇒ 消费+typed 提示)。
- **前台 SSE 完全复用 T6 缝**(sse_client/StatusBundle 不重写):前台
  流是刷新提示通道;后台送达是推送渠道(真机腿)的职责,本票不改
  T6 生命周期裁决。

## T8(naslo-0t4.5.9)产品边界

- **安全子集裁决(票面灵魂)**:mobile v1.x 只暴露 observe(list/
  record/runtime 六事实)、start、stop、有界日志回看;**卸载(DELETE)、
  删除数据(data/delete)、升级(upgrade)不提供入口**。缺席理由如实
  区分:这三种破坏性/重大动作的**管理 API 已完成**(M9 面 + 生成客户端
  齐备),不暴露是**移动端范围裁决**(web 端有逐字输入应用名+If-Match
  重读的强确认流;手机上误触的爆炸半径不该有这条路径),不是 API 未
  完成。裁决结构化执法在 `src/api/nasd_client.dart`:facade 不含三个
  破坏性方法(UI 无法绕过),源级绊线钉在 `test/apps/apps_seam_test.dart`
  (facade 无破坏性方法 + 生成客户端仍有=两种缺席理由可对照)。列表页
  安全子集注记向用户说明同一事实。
- **启停回执三态不折算**(T6 取消纪律先例):启动/停止回执 = 引擎 ps
  读回(AppRuntimeView 六事实:command/uid/services/redriven/adjudicated/
  parked)逐字呈现;`parked=true`(结局不可证,腿已登记待观察收口)渲染
  为 UNCERTAIN 状态,不是成功也不是失败;传输层无应答 = typed
  UNCERTAIN(提示先观察再操作,绝不盲目重试)。
- **409 DEPENDENCY_BLOCKED 双事实呈现**:被拒的启动不是单纯失败——
  compose Up 可能已执行而隔离未能确认(isolation.go §7),容器运行事实
  与拒启事实同面如实。HTTP 409 只携带错误信封(装配以 (zero, err) 应
  答),容器事实由 store 在拒收后重读 GET /runtime 取得:屏面上拒绝
  信封逐字 + 双事实说明文案 + 刷新后的观察面同屏。409 后的观察重读
  失败时两处错误各自呈现,不互相吞。
- **观察面词汇逐字**:service state/health 是引擎原词不折算;health 空
  = 无 HEALTHCHECK 声明,绝不渲染为 healthy;空 services = 项目缺席的
  诚实事实;日志空文本 = 安静项目的诚实事实。日志是有界回看(tail
  100/1000/10000,服务端预算 1..10000),不是实时流,刷新即重读。
- **多 NAS 隔离**:列表/详情 store 按会话生存,骑该实例 cookie jar
  (两实例 apps 互不可见,钉测);无跨实例状态。
- **T8 spec 缺口登记**:openapi.yaml 的 /api/v1/apps/{uid}/upgrade
  If-Match 参数 description 含 YAML flow 标量裸逗号(解析出幻影键),
  generator 严格校验拒绝;spec 原文只读,修复在 fill_known_spec_gaps.py
  临时副本上逐字节进行(登记见 `tools/known-spec-gaps.txt` T8 段)。
  上游加引号后本登记随之删除。

## T5(naslo-0t4.5.6)产品边界

- **持久队列**:队列行 = 资产标识(assetId 是平台不透明 id、去重键;
  fileName/byteSize/mtime 是身份锚)+ 目标目录 + 上传状态锚
  (sessionUid + create 时整文件 digest + 服务端 frontier 副本;服务端
  frontier 永远是唯一进度权威,行内只是锚/显示副本)。索引是每实例文档
  目录下的一个 JSON(offline_store 目录边界隔离先例);每个服务端证实
  事实都会先落盘再走下一步(写后必观察:tmp→rename→重读比对),进程在
  任意点死亡都留下按服务端事实恢复的行。重启后 `active` 行归位为
  `queued`(锚原样随行)——当下没有东西在跑,queued 才是诚实状态。
- **跨进程续传腿**(T4 留给本票的腿,已落实并钉测):行带锚即走
  `engine.resume`——GET 会话视图为权威,chunk 从**服务端 frontier** 继续,
  create 永不对活会话重放;任何字节移动前先重算本地 digest 对锚,漂移 =
  typed 本地拒绝(asset-changed,零字节发出)。会话已被服务端关闭
  (ABORTED/空闲 GC/404)是已证事实+可证明恢复条件:行退回 queued 清锚,
  每 pass 有界重造**一次**,再现即停,永不盲循环。暂停是协作式 keep 模式:
  会话留在服务端 frontier(UploadPaused),行退 queued **带锚**;未续传的
  会话归服务端 24h 空闲 GC 窗口,不是客户端簿记。
- **执行承诺只到本屏前台**:队列只在照片备份屏打开时前台消耗;关屏、退
  后台、进程死亡都只是留下行与锚,下次打开归位+续传。这**就是**本构建的
  全部执行承诺,不多写一行。
- **三如实**:权限 granted/limited/denied/unbound 四态一等呈现——
  unbound(shipped 构建无平台绑定)不是错误:选择动作 typed 拒绝+真机腿
  文案,不伪造 picker;limited(Android「选中的照片」/iOS 限额)不折叠进
  granted/denied。后台执行 unbound/foregroundOnly/budgetedBackground 三态
  文案如实,**每种措辞都写明不承诺无限后台执行**。节电 true/false/unknown
  三态:observed ON 队列真停(行不动、零 wire 调用)且横幅点名系统实况;
  解除只随再观察(下一次 drain 入口即再观察),用户恢复键不覆盖节电事实;
  unknown(缝未绑定)如实渲染,绝不伪造「正常」。
- **UNCERTAIN 一等呈现**:commit 503 停车,服务端证据(code/message)逐字
  上行,CONFIRM/ABANDON 走服务端命名通道(CONFIRM→committed 带逐字
  publishedPath;ABANDON→清锚重排,备份意图不丢)。typed 本地失败
  (asset-gone/asset-changed/unreadable)按本地事实文案呈现,服务端拒绝
  逐字呈现,两类永不互相改扮。
- **卫生**:队列行只有显示元数据,凭据材料**没有字段可走**
  (PushContentPolicy 检测器钉在落盘字节上);照片路径/文件名只存在于
  应用内认证面——本功能 v1 不产生任何 OS 通知。
- **删除语义**(删除资源 ≠ 删除数据):移除记录只删本机队列行——已备份
  的服务端对象永不触碰,未决会话留给服务端空闲 GC 或用户的显式裁决。

## T7 FCM/APNs NAS 侧推送中继

后端 `push` 渠道在 worker 发送时按收件 principal 读取 `push_devices`；
没有登记设备时渠道成功,站内通知仍是唯一事实源。每台 NAS 选择一个
provider,因为设备登记行没有平台字段。支持 FCM HTTP v1 service account
和 APNs token `.p8`。

部署配置只用 `nasd serve` 非秘密 flags 与两个显式秘密环境变量：
`-notify-push-provider fcm` 配 `NASLO_FCM_SERVICE_ACCOUNT_JSON`；
`-notify-push-provider apns` 配 `-notify-push-apns-team-id`、
`-notify-push-apns-key-id`、`-notify-push-apns-bundle-id` 和
`NASLO_APNS_PRIVATE_KEY`。APNs 开发签名设备另加
`-notify-push-apns-sandbox`。service-account JSON 与 `.p8` 私钥只在
进程内存中使用,不会进入 argv、数据库、通知载荷或错误文本；配置不完整
时启动拒绝。

provider 出站消息是 data-only。FCM `message.data` 严格只有
`uid/kind/severity/title/body` 五个字符串键；APNs 自定义键同为这五项,
外层另含 APNs 要求的 `aps.content-available=1` 控制字段。设备 token 只
作为 provider 路由目标,不进入 data payload。服务端用 fake HTTP server
钉住请求形状及 payload 五键清单,不向真实 FCM/APNs 发流量。标题和正文
出站前也执行上方内容卫生清单。

网络、429 和 provider 5xx 返回瞬态失败,交给 notify worker 的封顶指数退避
和 24 小时投递生命周期；渠道内不重试。FCM `UNREGISTERED`、APNs 410
`Unregistered`/`BadDeviceToken` 会按 principal 删除设备关联并读回；其他
确定性 provider 拒绝(包括 `INVALID_ARGUMENT`、凭据/topic 错误)直接作为
typed terminal failure 记为 `EXPIRED`,不进入退避链。设备删除失败同样终止
当前通知,避免反复向确定无效令牌投递(NX-0424)。

客户端 `FirebaseDeviceTokenSource` 已在组合根绑定。发行构建通过
`--dart-define` 提供 `NASLO_FIREBASE_API_KEY`、`NASLO_FIREBASE_APP_ID`、
`NASLO_FIREBASE_SENDER_ID`、`NASLO_FIREBASE_PROJECT_ID` 四项 Firebase
公开客户端配置；不包含 NAS 侧 service account 或 APNs 私钥。Firebase
在启动时异步绑定接收/点击流，缺配置不会阻断应用启动或登录；系统通知
授权弹窗只在用户登记时请求。
`NASLO_PUSH_PROVIDER` 默认为 `fcm`；iOS 直接 APNs 构建显式设为 `apns`。
一个安装的 token 类型必须与它登记的每台 NAS provider 相同，客户端
不能从当前设备登记 API 推断 NAS 的 provider。Android 不接受 APNs
模式；iOS FCM 获取前先检查 APNs token 已就绪，未就绪只拒绝不盲重试。
Android 需要 Google Play services；iOS 已声明 remote-notification 与
development APNs entitlement，发行签名需匹配实际 provisioning profile
和 NAS sandbox/production 配置，Firebase iOS 项目须配置 APNs。

data-only 消息由客户端在前台/后台接收后创建本地通用通知，文案经
`PushContentPolicy` 白名单，只保存不透明 UID，不转发远端标题/正文、
URL 或敏感字段。冷启动读本地 notification launch details 与 FCM
getInitialMessage；温启动读本地点击回调与 onMessageOpenedApp。
点击以当前本机 token 匹配本地登记记录，只接受恰好一台仍在用户注册表
中的 NAS；零/多个匹配 typed 拒绝并保留已有意图，不猜当前 NAS，不跨
主机探测。唯一匹配才写 `{instanceId, notificationUid}`，温启动也撤下
详情路由并重走生物识别/vault/sessionAlive 门后读通知。多 NAS 同 token
来源无法区分仍是合同缺口；设备登记 API 未提供 provider 或来源身份。
token 轮换后需要用户重新登记，客户端不自动触发跨主体所有权转移。
隐私边界:
客户端只持有本机注册 token(普通存储,非凭据);凭据/密钥全部在
NAS 侧;通知面文案过内容卫生门。真机依赖:Play services / APNs
entitlement、真机冷启动点击、权限流(通知权限是 Android 13+/iOS
系统流已绑定，尚无真机验证）。

## 真机腿(T5 遗留,本票不承诺)

- `PhotoSource` 生产绑定:PhotoKit(iOS)/ MediaStore 或系统照片选择器
  (Android)经 platform channel 实现列举与 materialize(缝与队列/续传
  全链已回环钉测,绑定只是接线,无协议工作);
- `BackgroundExecutionProbe` / `PowerStateProbe` 真实绑定(Android 前台
  服务/WorkManager、PowerManager 省电状态;iOS BGTaskScheduler、
  ProcessInfo thermal/power 状态)——绑定后 UI 文案即按实况切换,无需
  再改呈现层;
- 真机端到端:受限访问(iOS 限额照片 / Android 13+ 选中照片)下的选择
  与备份;系统杀进程→重开→同一会话按服务端 frontier 续传的实机验证;
  节电模式实机开关与队列停续的对照。

## 生产绑定(naslo-vkff / naslo-sbzz / naslo-49ci / naslo-zq7a)

以下绑定已随票落地(此前是 unbound 缝),真机验证仍未完成——无真机/
签名环境,不宣称通过:

- **照片库**(`dev.naslo/photos` channel):Android MediaStore(API 33+
  图像/视频双权限;API 34+ `READ_MEDIA_VISUAL_USER_SELECTED` =
  `limited`,不折叠进 granted/denied;bucket 相簿;SQL 级
  LIMIT/OFFSET 分页;ContentResolver 流复制原字节到每实例 scratch)/
  iOS PhotoKit(readOnly 授权、`.limited` 一等状态、smart+user 相簿、
  `PHAssetResourceManager` 写原字节)。iOS 无公开列时大小,`byteSize`
  如实报 0(身份锚是 materialize 时重算的 digest,不是大小)。资产
  分页经缝的 `offset/limit`;`__all__` 是通道契约的合成“全部照片”。
- **执行条件**(`dev.naslo/conditions` channel):节电 =
  PowerManager.isPowerSaveMode / ProcessInfo.isLowPowerModeEnabled
  (真实观测,ON 即停队列);后台模式两平台如实答 `foregroundOnly`——
  本构建不发布台服务/WorkManager/BGTaskScheduler,不谎报 background
  窗口。备份屏退后台协作式停在服务端 frontier(keep 模式),回前台清
  暂停并再观测;进程被杀后队列行与锚原样恢复(既有钉测)。
- **播放器**(`video_player`,Android Media3/ExoPlayer、iOS AVPlayer):
  计划 ticket URL 对 session baseUrl 解析,Cookie 头经
  `NasdClient.resourceCookieHeader`(资源路由逐请求校验会话;Jellyfin
  token 不出网关);能力上报按平台分列(hls 双端 true、字幕格式空——
  内核不渲染外挂字幕,由服务端烧录);上报只在真实渲染时发生
  (initialize+play 后 start、内核位置 progress、完成/销毁 stop);
  音轨/字幕/版本切换走重新 prepare(旧 session 先 stop、新 session
  再 start)。
- **相册**(naslo-zq7a):时间线/相簿双 tab;全屏查看器(翻页、缩放、
  视频经 `/video` 字节腿播放、收藏 PUT、回收站 DELETE 带确认、原图
  下载落每实例 downloads 后系统分享)。相簿资产走服务端真实契约:
  `timeline/buckets?albumId=` → `timeline/bucket?...albumId=`
  (没有相簿资产路由,不发明)。
- **Sync/Backup 只读详情**:同步冲突视图(GET jobs/{uid}/conflicts)
  与恢复点(GET backup/tasks/{uid}/points)逐字呈现;决议/恢复是高风险
  写动词,留在服务端确认流,客户端不给一键按钮。

仍缺(诚实登记):Files 写动词(mkdir/rename/move/delete/批量)——Core
Files API 只有读+TUS 上传,未提供即不伪造入口;Sync 手动运行/暂停
动词与 Backup 手动执行动词——Core 未提供(conflicts-resolve/rebaseline/
restore-submit 是另一类高风险面,不进移动端一键)。

## 官方集成安装/连接入口(naslo-l52m ②)

Photos(Immich)/Videos(Jellyfin)未安装时,入口不再是死路。屏读
`GET /api/v1/capabilities` 的模块事实(`available` 轴 = 已登记上游
实例数,装配注入的探针,不猜),据此呈现:缺什么(该官方集成未登记,
轴名逐字)、安装发生在哪(NAS 网页管理端/管理面;本部署未接线管理面
时如实这么说,不指向不存在的页面)、以及「重新检查」。装好后点一下即
可看到库。

客户端**不提供安装表单**:安装动词在 Manager 面,contentd 对该路径
typed 404(`internal/contentcore/routeprobe_test.go` 钉死),生成客户端
的安装动词路径在本客户端可达的 origin 上不存在——给个表单就是伪造
能力,比死路更坏。引导不是能力,无角色门:admin 与非 admin 会话看到
同一诚实状态。能力清单读失败(typed 拒绝/无信封)绝不折叠成「未安装」
——屏回落到内容面自己的 typed 状态。

## 真机腿(T7 遗留,本票不承诺)

- FCM/APNs 真机投递(需要上述 NAS 侧中继面落地,归后端票+集成票);
- 官方渠道 token/权限/本地通知与冷温点击绑定已实现，须真机验证；
  多 NAS 同 token 来源映射缺口仍阻塞这类点击，零/多个匹配只拒绝；
- 系统通知权限流真机验证(Android 13+ POST_NOTIFICATIONS / iOS 弹窗);
- 真机点击通知冷启动→生物识别门→重鉴权→详情 的端到端验证;
- 同 token 重登记=所有权转移的真机重装场景验证。

## 真机腿(T6 遗留,归 T7,本票不承诺)

- 后台 SSE/推送通知(§11.3 后台薄渠道;前台流已按 resumed/paused 闭环,
  后台送达是官方通知应用集成票的范围);
- 真机长时流验证(蜂窝/Wi-Fi 切换下的重连节奏)。

## 真机腿(T4 遗留,naslo-x9bz 已接线,真机验证未完成)

以下腿已随 naslo-x9bz 完成代码接线(生产绑定走 platform channel
`dev.naslo/files`,Dart 侧 `src/platform/native_files.dart`,缝测钉住
drain/ack/pick/capture/present 协议与本地文件路径校验):

- Android `ACTION_SEND` intent-filter → `IncomingFiles.deliver`
  (EXTRA_STREAM materialize 到本地 incoming 目录后投递);
- Android 相机 capture(`MediaStore.ACTION_IMAGE_CAPTURE`+FileProvider)/
  iOS `UIImagePickerController` 桥 → 同一缝;
- iOS Share Extension(target + App Group 共享容器交接,`.ready` 目录
  原子发布,主 app drain+ack 消费);
- 应用内文件选择器(Android `ACTION_OPEN_DOCUMENT` / iOS
  `UIDocumentPicker`)——生产上传入口,与 Share-to-NAS 共用缝;
- 系统分享/打开下载副本(Android FileProvider+chooser / iOS
  `UIActivityViewController`+`UIDocumentInteractionController`),只暴露
  完成的下载副本(路径白名单校验在原生侧);
- Files 面上传的跨进程续传(引擎腿 `UploadEngine.resume`/keep 随 T5 入
  库钉测;naslo-x9bz 落地 `upload_resume_store` 恢复书签:{uid,digest}
  会话开档即存、commit/裁决即清、服务端会话已关闭(404)时清锚转全新
  create,死 uid 永不重试)。

编译验证状态:Android 全腿已过 `flutter build apk --debug`(合并清单含
SEND filter 与 FileProvider authority,dex 含 MainActivity/
NasloFileProvider);iOS 腿(Share Extension target、AppDelegate 桥、
App Group entitlements)在无 macOS/Xcode 工具链环境写入,未编译验证。
仍需真机(环境无 adb/idevice 可用设备):各腿实机行为、以及文档目录
可见性(UIFileSharingEnabled / FileProvider)。

## 已知 spec 缺口(T4/T6 消费面)

- T4 roots 枚举面已随上游补齐(GET /api/v1/files/roots,oivm.2 路由 +
  seg8 文档):客户端不再带外钉根,进入 Files/照片备份时按会话枚举选根
  (单根直选、多根按 name 呈现、空/拒绝/不可达 typed 呈现),上传 create
  携带解析后的 rootId(naslo-i6yt;旧 `data` 字面钉已废除)。
- T6:GET /api/v1/events 端点覆写 topics=files(operation.changed 已发布
  总线但无 SSE 出口;notifications 无 topic);SSE 帧词汇不在 openapi。
  处置见 `tools/known-spec-gaps.txt` T6 段。
- T7:push-devices 设备关联面在 openapi 且生成客户端齐备;但通知→设备
  token 的投递腿(FCM/APNs 中继、推送消息形状)在 API/spec 中不存在。
  处置见 `tools/known-spec-gaps.txt` T7 段与上文评估段。
- T8:/api/v1/apps/{uid}/upgrade 的 If-Match description 含 YAML flow
  标量裸逗号(幻影键,generator 严格校验拒绝);apps 六+二路由与模型
  随 T8 再生成进入生成客户端。处置见 `tools/known-spec-gaps.txt` T8 段。

## 真机腿(随 T4-T7 竖切,本票不承诺)

- 照片队列的原生相册绑定与真实后台/节电探针(队列持久化与跨进程续传
  本身已入库并钉测,见 T5 真机腿清单);
- 生物识别真机(Face ID/Touch ID/指纹)实测;
- iOS Keychain / Android Keystore 真机读写与备份排除语义。

## 本次交付新增真机腿(naslo-vkff/sbzz/49ci/zq7a,均未真机验证)

- Android:MediaStore 列举/分页/materialize 实机行为;Android 14+
  部分授权(选中的照片)实机流;节电模式实机开关与队列停续对照;
  杀进程→重开→同一服务端 frontier 续传实机验证。
- iOS:PhotoKit 授权弹窗与限额照片(.limited)实机流;原字节
  materialize(含 iCloud 未下载资产的 typed 拒绝);Share Extension 与
  照片库在真机的协同。
- 播放器:ExoPlayer/AVPlayer 对 DirectPlay/Transcode/HLS 计划的真实
  渲染;Range/seek 行为;音轨/字幕切换的重新 prepare 实机流;横竖屏
  与全屏旋转。
- 相册查看器:翻页/缩放手势、照片视频混排、原图下载后系统分享的
  真机路径。
- 构建验证:Android 侧新桥已过 `flutter build apk --debug`(合并清单含
  READ_MEDIA_IMAGES/VIDEO/VISUAL_USER_SELECTED 与 READ_EXTERNAL_STORAGE
  maxSdk 32;dex 含 PhotoLibraryChannel/ExecutionConditionChannel);iOS
  侧新桥(PhotoKit/ProcessInfo)在无 macOS/Xcode 工具链环境写入,未经
  编译验证;Flutter 侧 analyze/test 全绿(见自检节)。
