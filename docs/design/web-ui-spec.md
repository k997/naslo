# NASlo Web UI 最终实现规范

> 实现输入文档（用户提供，2026-10-09）。实现时以本规范为输入，不从历史对话推导额外功能；无法从规范确定的细节，优先与现有架构一致、复杂度较低的方案；新增产品行为必须单独提出。

## 1. 目标

实现面向个人及家庭用户的轻量 NAS Web Desktop。

视觉语言借鉴现代 macOS 的窗口、桌面、Dock、排版和材质层次。所有应用图标均为 NASlo 原创设计，不得复制 Apple 或其他产品的图标。

设计原则：精致、亲切、专业、易用、高信息效率。

本规范独立生效，不依赖任何历史聊天、设计版本或参考图才能理解。

## 2. Desktop

### 布局

- Desktop 占满浏览器可用区域。
- 桌面背景支持官方壁纸与自定义图片。
- 默认壁纸为 NASlo 原创自然湖景；浅色主题以柔和晨光呈现，深色主题使用同一图像并加深遮罩。登录页、首次安装向导和桌面共用同一壁纸主题面。
- 桌面图标默认在左侧,按两列网格排列。
- 桌面图标尺寸 72px,文字居中显示。
- 底部 Dock 居中悬浮,保留常驻入口及运行应用。
- 窗口在 Desktop 工作区内独立浮动。
- 窗口默认开启尺寸:Dashboard 580×640;Settings 960×680;Files/Network/Media/Photos 880×600(仅默认值,resize/maximize 不受限)。

### 顶栏与全局面板

- 顶栏右侧状态入口(任务中心/通知中心/传输)统一为 Lucide 功能图标 + aria 标签,不使用文本字形或文字标签。
- 三个全局面板(任务/通知/传输)的开关、面板头工具钮同样使用功能图标;错误通知永不自动消失,信息通知自动消失。

### 窗口管理

支持 move、resize、minimize、maximize、focus 和 z-order。

- 普通管理 App 默认 singleton。
- Dashboard 为 singleton。
- Files 支持多窗口。
- 最大化后 Dock 保留。
- 子操作优先在父窗口内显示 Dialog。
- 不实现多桌面、复杂 Docking、跨窗口对象拖放。
- F5 仅恢复必要 App/Window 描述，并重新读取后端状态。
- 新登录不恢复上次完整 Workspace。

### Dock

- 底部居中，窗口视觉与内容区域分离。
- 使用轻微半透明、柔和阴影及圆角容器。
- 包含 Launcher、Pinned Apps、Running Apps。
- 同一 App 多窗口按 App 分组。
- 活跃应用显示底部指示点。
- Hover 可以轻微放大，但不得使用夸张鱼眼效果。
- Dock 外观不改变原有 Taskbar 业务语义。

## 3. 视觉系统

### 色彩

Light：
- Background `#F7F8FA`
- Surface `#FFFFFF`
- Secondary `#ECEEF2`
- Border `#D7DAE1`
- Text `#2C313A`
- Accent `#2F6FED`

Dark：
- Background `#14161B`
- Surface `#1D2026`
- Raised `#2B2F38`
- Text `#E6E9EF`
- Accent `#4F83F2`

状态：
- Success `#2E7D4F`
- Warning `#9A6700`
- Error `#D23F3F`
- Info `#51749C`

颜色统一由 Design Tokens 控制。功能组件禁止硬编码全局色彩。

### 造型

- Window Radius：12px
- Dialog Radius：12px
- Control Radius：6–10px
- Border：1px 低对比边框
- Shadow：活动窗口柔和阴影，非活动窗口降低强度
- 不使用大面积玻璃模糊
- 不使用夸张发光、强渐变边框或拟物纹理

### 字体

使用系统字体栈，兼容中英文。

- Window Title：15px / 600
- App Heading：22px / 600
- Section Heading：18px / 600
- Body：14px / 400
- Secondary：13px / 400
- Metrics：24–28px / 600

基础间距为 4、8、12、16、24px。

## 4. 图标系统

### 应用图标

采用现代轻拟物风格，参考概念图的体积感、留白与柔和材质。优先使用 NASlo 原创图标；也可使用许可证兼容的通用功能图形，但不得采用第三方产品标识或商标，并须保留来源与许可证。

- Squircle 圆角方形
- 柔和渐变
- 微弱高光
- 简化实体图形
- 少量立体层次
- 统一光照方向、透视与材质表现

禁止直接复刻 Finder、Time Machine、App Store、System Settings 等官方图形。

应用图标设计：

- Files：原创分层文件夹与空间结构
- Backup：原创循环备份符号
- Settings：原创系统调节装置
- Resource Monitor：原创波形与监控图形
- App Center：原创应用方块组合
- Logs：原创记录文档
- Media：原创播放与媒体图形
- Recycle Bin：原创回收容器
- Photos：原创相册/图像符号

应用图标和普通操作图标分离。

### 功能图标

统一使用 Lucide。

- 常规 18–20px
- 默认 1.75px 描边
- 不混用其他线框图标库
- 图标不能成为表达重要状态的唯一方式

## 5. Dashboard

Dashboard 是普通 singleton App Window。

### 默认内容与顺序

1. NAS 名称与系统健康
2. CPU、内存、网络实时指标
3. 资源变化趋势图
4. 存储空间及容量使用
5. 后台任务与通知摘要

不将 Dashboard 改为照片首页，也不建设 Widget 插件平台。

### 呈现

- 默认窗口参考尺寸：580 × 640px
- 支持 Resize / Maximize
- 采用紧凑型布局
- 指标使用大数字和辅助说明
- CPU、内存、网络采用细折线图
- 存储采用水平容量进度条
- 状态必须对应真实后端数据
- 未知状态显示未知，禁止虚构正常值
- 快捷操作只复用已有功能，复杂操作跳转对应 App
- 宽窗口将存储与实时指标放在主列，健康摘要、快捷应用和任务摘要共享侧栏；窄屏先显示存储、指标和健康，再显示快捷应用与任务，历史趋势排在后面。
- 未装配的可选读取合并到一处状态摘要；设备状态未能读取时显示“尚未确认”，HTTP/传输详情保留在展开区域。

## 6. App 内部管理界面

Storage、Users、Network、Settings 等应用采用：

Category → Resource List → Detail / Configuration。

- Settings 导航控制在 1–2 层。
- 列表保持专业管理软件的信息密度。
- 危险操作按风险分级确认。
- 错误就地显示,同时允许短通知。
- 重要通知进入持久通知中心。
- 全局搜索只负责查找和打开。
- 禁止通过 Disabled 状态泄漏无权查看的对象。
- 空状态 = 图标 + 一句话说明 + 前置动作按钮(动作复用既有功能,如空目录的上传);无动作可做的空态(如未接入存储)只说明事实,不虚构入口。
- 面向用户的管理文案不出现内部术语与票号(架构词、裁决编号、"face/plane/verb" 等);能力边界用用户语言说明,并指向真实入口(如"重启在 设置 → 原生服务")。
- 服务端拒绝/错误原文按 verbatim 纪律呈现,不受上一条约束。

## 7. 动效

- Hover：100ms
- Tooltip/Menu：120ms
- Dialog：160ms
- Window Open：180ms
- Minimize：180–200ms
- Tab：120ms
- Chart Update：200ms

窗口拖动和缩放实时跟手。

支持 reduced-motion，禁止无意义持续动画。

## 8. 响应式与移动端

桌面视图适配常见浏览器窗口尺寸。

窗口不能因屏幕缩小而产生不可操作的标题栏或关闭按钮。

Mobile 不复制 Window Manager；独立采用单窗口导航布局，复用产品语义与 API。

## 9. 技术与架构约束

- 复用 NASlo 现有 Web 技术栈。
- 复用现有 Theme Registry。
- 复用 Semantic Tokens 与 Shared Primitives。
- 不引入新的全局 UI 运行时。
- 不引入 Electron、桌面插件平台、多工作区系统。
- Generic App 默认使用其原有 Web 入口。
- Web UI 不成为权限或业务事实的权威。
- 服务端任务关闭窗口后按现有 Operation 语义继续运行。
- 所有文案支持既定 en/zh 语言集。

## 10. 交付要求

输出：

1. Desktop 完整画板
2. Light / Dark 主题
3. Dashboard 标准窗口
4. Files 管理界面
5. Settings 管理界面
6. App Icon 设计规范与原创图标
7. Dock、Window、Dialog、Button 等组件
8. Semantic Design Tokens
9. Hover、Focus、Disabled、Loading、Error 等关键状态

实现以代码与本规范为准；无 Figma 交付渠道时，以可运行实现 + 本规范作为设计事实源。

## 11. 验收标准

- 默认 Desktop、Dashboard、Dock、应用入口结构符合本规范。
- Light / Dark 的背景、内容、文字及状态色语义一致。
- NASlo 专用图标采用原创图形，或经确认许可证兼容且无第三方产品标识的通用功能图形；许可资产须附来源、哈希及许可证。
- Dashboard 内容完整，未被改造成新的首页产品。
- 普通管理界面保持较高信息密度。
- 组件使用统一 Tokens。
- 窗口行为满足现有 NASlo Shell 规则。
- 中英文切换不产生明显裁切或重叠。
- 无不必要的视觉动画和性能开销。
- 未引入超出需求的架构抽象。

## 12. 落地状态补充（naslo-l0be）

以下为当前实现的最终规则，与前文冲突时以本节为准：

- **窗口内容贴边**：内建应用的窗口 body 不再加通用内衬，应用根节点自管内边距（工具栏/侧栏直达窗沿，macOS 窗口解剖）；非应用窗口保留通用内衬。
- **Settings 侧栏分组**：分类按「通用 / 存储 / 网络 / 账户 / 系统」分组展示，组标签仅为小标题；单条目组不显示组标签（避免与条目重名成重复行）。选中分类为实色强调底 + 反白文字。
- **控件三态**：默认按钮为中性控件，主动作为实色强调底，危险动作为红字描边 hover 变红底；输入类控件（`.settings-input/.settings-select/.naslo-selector`）统一 32px 高、token 边框、hover/焦点态；登录页表单用 36px 宽松档。
- **错误呈现**：共享 errorBox 分层（映射人话 → 建议动作 → 逐字原文 → 折叠详情 → 可选重试）；服务未接入（NOT_FOUND 路由未挂载）以「此 NAS 尚未提供 XX 服务…」引导为主文案，逐字原文保留；读路径错误只就地呈现，不发 toast（error toast 永不自动消失，重复 toast 会跨窗口堆积）。
- **文件列表**：每行带类型图标（目录/文件/缩略图），mtime 经本地化短格式呈现（无法解析时回退原串），体积用二进制单位格式化。
- **Dashboard**：指标区为三张等宽 stat 卡（容器查询驱动，≥960px 存储与任务并排）；任务/通知状态 chip 语义着色（succeeded=绿、failed=红、uncertain/interrupted=琥珀谨慎色）；≤840px 紧凑模式下错误盒按钮升至 36px 触达高度。
- **共享 token 增补**：`--naslo-font-family-mono`、`--naslo-fill-hover/-active/-selected`、`--naslo-shadow-popover`。
- **ui/prompt.ts**：单字段 prompt 对话框（Zag dialog 机制，与 confirmDialog 同族），替代 `window.prompt`。
