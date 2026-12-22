// Package native — 非容器原生服务 Provider（naslo-lim.6；docs/
// architecture.md §7「非容器应用可登记已有原生服务或明确支持的二进制部
// 署，使用关联的宿主服务管理能力；不将任意可执行脚本纳入统一部署承
// 诺」）。
//
// 产品语义锚点（qna 侦察结论，2026-10-07）：
//   - qna 03 B.9：「systemd/OpenRC service → 只管理 NAS 已知、导入或
//     Provider 关联服务」——登记就是把一份宿主服务变成「Provider 关联
//     服务」；没有登记的服务不在管理面内（B.21「Full System Service
//     Manager → 不属于 Core」：本 Provider 不是通用服务管理器，只管显
//     式登记的实例）。
//   - qna 05 B.4：Service Adapter 提供 status/start/stop/… 等能力，由
//     systemd/OpenRC 具体实现——本包的观察面（is-active/is-enabled）与
//     启停腿（helper svc.unit.* 动作族）是 systemd 形态的落地。
//   - qna 05 B.6：普通权限可完成的读取不进 helper——is-active/is-enabled
//     观察由 nasd 直接 spawn（executil 编译期命令类）；start/stop 需要
//     宿主特权，进 nas-helper（svc.unit.start/stop 动作族）。
//   - 「明确支持的二进制部署」登记是另一条产品语义（部署形态，不是已
//     有服务导入），本票不落地——登记面为它保留，不发明。
//
// 登记闭环（architecture.md §3.2/§4.1，与 smb Provider 的 lim.2/lzw 先
// 例同构）：
//
//	登记   = 受控管理片段（NAS 自有记录文件 <DataDir>/native/<uid>.json，
//	         携带铸造 UID + unit 名 + 二进制路径）+ UID 进指纹
//	         （sha256(unit ⊕ binary ⊕ UID)，同 unit 重建携带新 UID 强制
//	         重新登记，旧登记显式 Retire）+ operator 显式提交（§4.1 导
//	         入语义：选择候选 → 确认 → 登记；登记时以 is-enabled 观察
//	         钉「已有」事实——unit 文件不在宿主上的登记 typed 拒绝）；
//	观察   = is-active / is-enabled 真实输出逐字呈现（词是事实，不折算
//	         成产品状态词；通道缺席/不可解析 = Unknown 如实上抛）；
//	管理启停 = NAS Admin 角色门 + 实例身份闸，不依赖 Process 授权
//	         → helper svc.unit.start/stop（argv 白
//	         名单 + unit 词形门）→ is-active 重观察结算（三态回执；
//	         exit 0 不是生效证据）；
//	撤权清理 = Retire：删除记录文件 + instance.Retire（移除 NAS 登记）——停止管理
//	         保留实际资源（§4.1），绝不触碰宿主 unit 本体。
//
// 身份判据（§3.2「原生部署的持久实例标识及其控制配置/数据存储的对应关
// 系」）：本 Provider 的持久身份锚是 NAS 自有记录文件（与 SMB 的托管片
// 段同位）。记录文件缺席/不可解析/UID 不符 → 拒绝出示证据
// （IDENTITY_UNVERIFIED）；记录携带的指纹与登记不符 → 争执落库
// （IDENTITY_CHANGED），原授权暂停，唯一出路是显式复确认或重新登记。
//
// 与 apps 域（6xx.2 generic/official/external-compose 三类）的关系：原
// 生服务登记不在那三类内（票面引 §7），本包走 provider instance 登记面
// （instance.Register/AuthorizeWrite/Retire），不进 apps Runtime 端口
// ——该端口的六事实（compose 项目/容器/镜像）对 systemd unit 无诚实映
// 射，强行适配即发明。
package native
