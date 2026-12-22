// Package network — 网络配置域：NIC/DHCP/静态地址/路由的观察与配置意图、
// Bond/VLAN/Bridge/防火墙的域模型与词表；经既有宿主网络栈工作，不自造网络栈。
//
// 依据：docs/architecture.md §10「网络只覆盖 NIC、DHCP/静态地址、路由、
// Bond/VLAN/Bridge 和 NAS 相关防火墙规则……保留其他规则；无法安全局部
// 修改时拒绝」；docs/02-requirements-summary.md §11（Core 不做 DNS/DDNS/
// VPN/反代/公网平台/完整 firewall console）。naslo-dz8.1（M14 首票）。
//
// 本轮落地（最小产品面，票面裁决）：
//
//   - observe.go / observe_link.go：网络观察面——枚举链路/地址/路由
//     （`ip -json addr show`、`ip -json route show`、`ip -d link show`、
//     /proc/net/dev）
//     与可选明细面（Bond/VLAN/Bridge 的设备类型与键值，observe_link.go，
//     testdata/netns-link-*：unshare -rn 真实采集，原则 9）。证据源走
//     Source 端口注入（明细/防火墙是可选接口 LinkDetailSource/
//     FirewallSource），单测用 fixture 字符串，不碰真实网络。
//   - intent.go：配置意图面——静态地址/路由 + 链路设备（bond-create/
//     vlan-create/bridge-create/link-remove/link-master/link-unmaster/
//     bond-primary）+ DHCP 写腿（dhcp-enable/dhcp-disable）+ MTU
//     （mtu-set，naslo-dz8.4）的意图词形校验、对新鲜观察的预览
//     （PreviewApply，零变更）与 Apply 形状。成员收编是一词一动作
//     （link-master），回退
//     反演逐条可证；收编编排腿已落地——bond 母口的 admin-down quirk
//     预检（内核对 admin up 成员逐字拒绝 enslaving，本机 6.x 全部
//     bonding 模式实测；收编成功时内核自动拉起成员，「up」是收编效应
//     不是动作，ReasonMemberAdminUp 在 spawn 之前拒绝确定性失败）。
//     bond primary 执行轴已落地（本票余残唯一硬缺口闭合）：一词一动作
//     bond-primary，配方与结算锚按 tests/vm network-vertical.sh U4/p1-2
//     钉定执行——ip link set dev <bond> type bond primary <member>，
//     结算锚 = 收编后 -d 明细的 primary 键（实机钉定：内核对非成员
//     静默接受设置且 -d 不回显，写后读回只对已收编成员可证，故预检
//     ReasonPrimaryNotMember 拒绝非成员/批内已脱离成员——与收编编排
//     衔接，批内先 link-master 再 bond-primary）；回退反演 = 改回变更前
//     观察证明的 primary，变更前不可证 primary 的批拒绝产出回退依据
//     （词表没有清空 primary 的词，保守方向）。MTU 轴（dz8.4）：一词一
//     动作 mtu-set，词形 ip link set dev <x> mtu <n>（netns 实机钉定
//     2026-10-08）；词界 1..INT_MAX（iproute2 的 mtu 解析上界，实机钉
//     定），设备类型专属的内核 minmtu/maxmtu 界（ether 68..65535、
//     dummy/lo 不设限）不进词表——越界是内核侧观察到的失败终态，执行
//     后强制重观察按未生效如实结算；admin DOWN 接口照常受理（实机钉
//     定），无 UP/DOWN 前置臂；结算锚 = addr 面链路头 mtu 值；回退反
//     演 = 改回 before 观察证明的值（纯 ip 单命令，裸脚本行可表达）。
//     意图台账的持久
//     化不落在本票：远程修改的「预览→保存恢复依据并安排限时回退→应用
//     →确认」安全流程是 naslo-dz8.2（本票 BLOCKS 它），台账与回退依据
//     随该票落。
//   - apply.go：Apply 执行腿（architecture.md §10 已入文裁决：iproute2
//     经 nas-helper 受控动作族执行）——HelperApplier 实现 Applier 端口：
//     决策锚重验（ExpectedDigest 形态）→ 基线重验（零执行门槛）→
//     逐条 动作执行 + 强制重观察结算（三态：确认/未生效如实/
//     UNCERTAIN，exit 0 不是证据）→ 步进预检拦外部漂移与批内级联；
//     helper 不可达 = typed DEPENDENCY_BLOCKED。回退产物 =
//     InvertPlan/RenderRollbackScript 纯函数渲染的可人审计纯 ip 脚本
//     （恢复依据锚定在变更前观察上）；落盘与宿主定时登记归 dz8.2。
//   - firewall_observe.go：nftables 规则集枚举面（`nft -a list ruleset`
//     解析为表/链/规则计数 + 逐规则观测记录（handle 尾注/comment 词
//     形），AttributedFirewallRules 归属投影：comment 前缀 naslo:<id>
//     是 managed 唯一凭证，无凭证=external 永不触碰；testdata 两件真
//     实采集）——「保留其他规则/外部规则不被触碰」判定与外部规则保留
//     闸（PlanFirewallChange）的事实基础。红线：只做枚举观察与归属凭
//     证判定，本域仍没有防火墙写动作（写腿=后续批；golden 节点无 nft
//     userspace，写腿须按能力缺席 typed 拒绝）。primary 轴的模式限制
//     已入预检（用户裁决 2026-10-07「收紧」：primary 仅 active-backup/
//     tlb/alb，bondPrimaryModes 与 ValidateBondSpec 同表单点，
//     ReasonPrimaryModeUnsupported）。
//   - safety.go：管理面存活预检（票面验收「配置变更不得锁死管理面」）——
//     纯函数：把意图投影到观察上，至少一条管理路径（UP 链路 + 全局作用
//     域地址）必须存活；证据缺口按不存活处理（fail-closed），组合不安全
//     整批拒绝（能力不完整就拒绝）。收编成员按安全词表不再是管理端点。
//   - topology.go：Bond/VLAN/Bridge 的域模型与封闭词表 + 纯校验。
//
// 执行腿的 helper 侧（internal/helper/actions_network.go 与
// actions_link.go）：network.addr/route 四动作 + network.link 五动作
// （link.add/del/master/nomaster/primary），同构形态（TypedSpec 严格解码/
// argv 导出纯函数/词形门前置/声明超时）。
//
// VM 腿清单（真机动作，tests/vm；U1-U3 已由 naslo-kok 轮跑完，见票注；
// U4 余量腿配方已入库 network-vertical.sh——netns link 四动作真改真读
// 回、admin-down quirk 钉序双臂、primary 回显时机、golden -d 键集重采
// 过 ParseDetailLink、节点 nft 规则集过 ParseNftRuleset——待 VM custody
// 与用户 ACK 后实跑）：
//   - U4 待跑闭合项：golden 6.12.0 上 quirk 双臂逐字复核（若 UP 成员
//     收编竟被接受，域预检 ReasonMemberAdminUp 按证据回调）；真实双
//     物理口收编与 802.3ad LACP 协商观察（需真交换机侧环境，netns 内
//     如实登记不可观察）；
//   - nft 规则集的 managed/external 归属判定腿（本域只有枚举面，无写
//     动作词表；枚举证据采集配方在 U4/i）；
//   - 远程修改的限时回退落盘与宿主定时登记（naslo-dz8.2）——已落地：
//     rollback.go/rollback_script.go/rollback_helper.go 编排 +
//     helper rollback 三动作族（systemd-run transient timer；at 在
//     golden 缺席，实机选型证据见 actions_rollback.go 文件头与
//     network-rollback-vertical.sh L0）；真机竖切 VERDICT PASS
//     （断联回退/新地址确认/外部修改停止/无回退拒绝，2026-10-08）。
package network
