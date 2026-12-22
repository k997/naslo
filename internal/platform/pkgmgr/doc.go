// Package pkgmgr — PackageManager Adapter：apt/dnf/pacman/zypper 的探测与
// 安装；缺依赖 → 提示 → 用户确认 → 安装；宿主不可用而容器可替代时告知
// 选择，绝不静默切换（docs/architecture.md §13 安装；§7 运行能力探测决定
// 功能可用性）。
//
// 三条硬裁决落地：
//
//  1. 「缺依赖时明确说明并经用户确认安装」——flow.go 的确认流状态机把
//     Confirm 钉成 Installing 的唯一入口；未确认的安装请求得到 typed
//     PKG_CONFIRMATION_REQUIRED，不存在绕过用户的状态序列（表驱动负例钉测）。
//  2. 「宿主/容器替代方案由用户选择」——探测全部不可用且有容器替代时，
//     流停在 prompt(alternative_choice)（告知各家的不可用原因 + 替代引用），
//     用户显式选择后流以 alternative_chosen 终结并把编排交还调用方；从该
//     状态到 Installing 不存在任何转换（负例钉测）。
//  3. 「运行能力探测决定功能可用性」——probe 是三态（available /
//     unavailable / unknown）：exit≠0 是不可用；typed kill、输出不可解析
//     是 unknown——unknown 绝不折叠成不可用，也不冒充可用（诚实降级，
//     拒绝 fail-open）。
//
// 全部子进程交互注册为 executil 编译期命令类（commands.go，smb/container
// 同规）：绝对路径 LookPath、argv 白名单 + builder/policy 互钉
// （CheckClassShape）、缺工具 → 类不注册 → typed EXEC_CLASS_UNREGISTERED。
// install 类是效果发出型，CancelSafe=false——被杀一律 EXEC_UNCERTAIN，
// 上层只重观察、永不盲重试（lessons/concurrency.md §3）。
//
// 安装成功绝不以 exit 0 单独定案（写后必观察）：RunInstall 在 exit 0 后
// 逐包重读安装状态，重读缺失 → Failed；重读失败 → Uncertain——不谎报
// （lessons/config-mutation.md §1 的安装版）。
//
// 领域归属：本包只做宿主包管理这一层能力；缺依赖的业务判断（哪个应用
// 需要什么）由调用方（应用域）传入 Dependency 声明，容器替代的执行留在
// 容器域——跨模块操作只在其业务归属模块编排（architecture.md §4 协作）。
//
// 接线现状（naslo-f57y4，如实登记）：本包当前零生产消费方——没有任何
// 二进制 import 它（go list -deps ./cmd/... 可复核），commands.go 的
// init() 自注册 12 个 executil 类也因此没有生产执行面的消费者。§13「按需
// 安装依赖」的接线未落地，登记在 naslo-0jac8；本包保留为那一步的已验收
// 能力（确认流、三态 probe、真机 pacman 竖切），启用时由触发点（缺依赖
// 的应用安装/功能面）注入调用方，不做撤包大动作。architecture.md §13 的
// 发行版验证表引用 pkgmgr/vertical_test.go 作为 capability 验证记录——
// 它验证的是本包的能力事实，不是生产接线状态；接线落地前不宣称产品内
// 可用的按需安装。
//
// 参见 docs/architecture.md §7/§13、票 naslo-uty.5/naslo-0jac8。
package pkgmgr
