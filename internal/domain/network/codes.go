package network

import (
	"net/http"

	"naslo/internal/errs"
)

// network 域 wire 错误码(architecture.md §12:未知观察、不支持、结果
// 不明分别表达;域内 Declare 先例, errs 包不动)。
const (
	// CodeSourceFailed 是本域自己的证据读取面失败(/proc/net/dev 读不出
	// 等):证据通道没给出答案,重观察后可重试。子进程的 typed 结局
	// (EXEC_*)原样上浮不化妆(system 域 runChecked 同姿势)。
	CodeSourceFailed errs.Code = "NETWORK_SOURCE_FAILED"
	// CodeObservationMalformed 是证据源给了答案但不是钉死的格式:协议
	// 偏差,重试永不自愈(原则 6:确定性失败不重试),Terminal。
	CodeObservationMalformed errs.Code = "NETWORK_OBSERVATION_MALFORMED"
	// CodeIntentInvalid 是配置意图的形状拒绝:netip 解不开 CIDR、链路名
	// 非法、词表外取值——spawn 之前可判定的纯事实。
	CodeIntentInvalid errs.Code = "NETWORK_INTENT_INVALID"
	// CodeApplyBlocked 是配置意图被安全预检拒绝:管理面存活预检不过、
	// 目标事实与观察不符(已存在/不存在)、外部规则不可安全局部修改、
	// Apply 腿缺席——拒绝是决策,原因走 typed reason token。
	CodeApplyBlocked errs.Code = "NETWORK_APPLY_BLOCKED"
)

func init() {
	errs.Declare(CodeSourceFailed)
	errs.Define(CodeSourceFailed, http.StatusBadGateway, errs.RetryRead)
	errs.Declare(CodeObservationMalformed)
	errs.Define(CodeObservationMalformed, http.StatusBadGateway, errs.Terminal)
	errs.Declare(CodeIntentInvalid)
	errs.Define(CodeIntentInvalid, http.StatusUnprocessableEntity, errs.Terminal)
	errs.Declare(CodeApplyBlocked)
	errs.Define(CodeApplyBlocked, http.StatusConflict, errs.Blocked)
}

// Apply 预检拒绝的 typed reason token(CodeApplyBlocked 的 details 键
// "reason";拒绝是决策不是传输错误,mountprobe 词表同型)。
const (
	// ReasonLinkUnknown:意图指向的链路不在观察里——没有证据就拒绝,不猜。
	ReasonLinkUnknown = "NETWORK_LINK_UNKNOWN"
	// ReasonAlreadyPresent:要添加的地址/路由已经观察到——添加一个已存在
	// 的事实不是幂等写,是意图与观察矛盾的信号,拒绝(重读后重规划)。
	ReasonAlreadyPresent = "NETWORK_ALREADY_PRESENT"
	// ReasonNotPresent:要移除的地址/路由没有观察到——移除一个不存在
	// 的事实同样拒绝,不装成功。
	ReasonNotPresent = "NETWORK_NOT_PRESENT"
	// ReasonAdminPathLost:投影后没有任何管理路径存活——变更会锁死管理
	// 面,整批拒绝(票面验收:配置变更不得锁死管理面,fail-closed)。
	ReasonAdminPathLost = "NETWORK_ADMIN_PATH_LOST"
	// ReasonApplyLegPending:Applier 端口没有装配实现(VM 腿未落地)——
	// 形状存在、腿缺席,typed 拒绝不是静默装成功。
	ReasonApplyLegPending = "NETWORK_APPLY_LEG_PENDING"
	// ReasonExternalRuleUnsafe:防火墙变更触及不能证明归 NAS 管理的规则
	// ——保留外部规则;无法安全局部修改时拒绝(architecture.md §10)。
	ReasonExternalRuleUnsafe = "NETWORK_EXTERNAL_RULE_UNSAFE"
)

// Apply 执行腿(naslo-dz8.1)追加的拒绝 token:执行编排的每个诚实结局
// 都有机器可分支的词形(Details["reason"],CodeApplyBlocked/依赖码共用
// 词汇表,拒绝是决策不是传输错误)。
const (
	// ReasonPlanDigestMismatch:提交批的 canonical digest 与操作员确认
	// 过的 PlanDigest 不符(ExpectedDigest 形态,lim.2 同型)——旧批或
	// 被改批,拒绝(§4.3 拒绝旧提交)。
	ReasonPlanDigestMismatch = "NETWORK_PLAN_DIGEST_MISMATCH"
	// ReasonPlanDrift:计划的事实前提在基线/步进预检中不再成立(外部
	// 变更或批内级联,如删地址连带内核回收直连路由)——停止执行而非
	// 猜测,零静默覆盖;Details["intentReason"] 携带底层裁决词形。
	ReasonPlanDrift = "NETWORK_PLAN_DRIFT"
	// ReasonHelperUnreachable:helper socket 拨号失败——效应未发出,
	// 零副作用;依赖恢复后走完整 预览→确认→应用 重入。Details 携带
	// "index"(中断下标)与 "confirmedCount"(已确认前缀长度)。
	ReasonHelperUnreachable = "NETWORK_HELPER_UNREACHABLE"
	// ReasonIntentNotEffective:动作已执行(含 exit 0)而强制重观察证明
	// 意图事实不成立——未生效如实回答,绝不折成成功,重观察后重规划。
	ReasonIntentNotEffective = "NETWORK_INTENT_NOT_EFFECTIVE"
	// ReasonSettleUnproven:执行后重观察拿不到答案(观察源失败/证据面
	// 缺口)——结果不明(CodeOperationUncertain),禁盲重试;先恢复观察
	// 通道,再重观察重规划。
	ReasonSettleUnproven = "NETWORK_SETTLE_UNPROVEN"
	// ReasonEvidenceIncomplete:当前观察缺剩余批要读的证据面(路由面
	// PARTIAL 覆盖)——拒绝在残缺证据上预检/执行(fail-closed)。
	ReasonEvidenceIncomplete = "NETWORK_EVIDENCE_INCOMPLETE"
	// ReasonRollbackAnchorMissing:回退依据的反演意图在变更前观察中不
	// 成立——恢复依据锚定在观察事实上,不锚定在计划的乐观假设上。
	ReasonRollbackAnchorMissing = "NETWORK_ROLLBACK_ANCHOR_MISSING"
	// ReasonEnslavedElsewhere:link-master 的目标成员已在别的 master 之下
	// (观察或批内计划)——本批词表没有重收编/换主语义,先 link-unmaster
	// 再收编(与路由的「先删后加拆批」同一裁决)。
	ReasonEnslavedElsewhere = "NETWORK_LINK_ENSLAVED_ELSEWHERE"
	// ReasonMemberAdminUp:link-master 的目标成员是 bond 母口且成员
	// admin up——内核对 admin up 成员的 bond 收编是确定性拒绝(实机钉定
	// 逐字「Device can not be enslaved while up」,全部 bonding 模式,本机
	// 6.x 实测),spawn 之前拒绝而非派发后看它失败(纪律 6);成员的
	// admin down 由批外完成(本词表没有链路状态意图)。
	ReasonMemberAdminUp = "NETWORK_MEMBER_ADMIN_UP"
	// ReasonPrimaryNotMember:bond-primary 的目标成员不是该 bond 的成员
	// (观察 master 事实与批内收编计划都不指向本 bond)——primary 只对
	// 已收编成员有可证事实(实机钉定:内核对非成员静默接受设置且 -d
	// 明细不回显 primary 键,写后读回不可证;本机 7.2.0,2026-10-07),
	// spawn 之前拒绝而非派发一个不可结算的效应(纪律 5/6)。
	ReasonPrimaryNotMember = "NETWORK_PRIMARY_NOT_MEMBER"
	// ReasonPrimaryModeUnsupported:bond-primary 的目标 bond 模式不在
	// primary 支持词表(active-backup/balance-tlb/balance-alb;用户裁决
	// 2026-10-07「收紧」,域预检镜像模型层 ValidateBondSpec 的同一限制,
	// bondPrimaryModes 同表)——其余模式内核静默接受设置但永不消费,
	// 是写后读回也不可证效的死效应,spawn 之前拒绝(纪律 6)。
	ReasonPrimaryModeUnsupported = "NETWORK_PRIMARY_MODE_UNSUPPORTED"
)

// 远程修改安全流程(naslo-dz8.2,architecture.md §10)追加的拒绝 token:
// 预览→保存恢复依据并安排限时回退→应用→新地址确认的每个诚实结局都有
// 机器可分支的词形(Details["reason"],拒绝是决策不是传输错误)。
const (
	// ReasonRemoteFamilyUnsupported:意图批含首阶段不支持安全回退的动
	// 作族——用户裁决(2026-10-07)只依赖已入账且能证明回退反演的
	// static-address/address-remove/static-route/route-remove 族;用户
	// 裁决(2026-10-11)把 dhcp-disable 以「同批配对静态地址」的组合词
	// 形态准入(见 ReasonRemoteDhcpDisableUnpaired);dhcp-enable/fw/链路
	// 等其余词在远程面继续 typed 拒绝,登记为后续扩展(需同款回退证明)。
	ReasonRemoteFamilyUnsupported = "NETWORK_REMOTE_FAMILY_UNSUPPORTED"
	// ReasonRemoteDhcpDisableUnpaired:远程批的 dhcp-disable 没有同链路
	// static-address 同批配对(或配对词不在 disable 之前)——用户裁决
	// (2026-10-11):关闭 DHCP 必须同时设置静态地址。netplan 布局下
	// DHCP=no 会使 networkd 移除一切地址(naslo-t55k 实钉),裸 disable
	// 是必然断联批;计划校验期 typed 拒绝,零网络效应(既有诚实拒绝
	// 语义的保留形态,错误信息给出原因)。
	ReasonRemoteDhcpDisableUnpaired = "NETWORK_REMOTE_DHCP_DISABLE_UNPAIRED"
	// ReasonRollbackPending:已有一个限时回退在 pending(本次变更范围
	// 协调:同一时刻至多一个未决远程变更)——新变更拒绝,先确认或等
	// 回退落地。
	ReasonRollbackPending = "NETWORK_ROLLBACK_PENDING"
	// ReasonRollbackScheduleUnconfirmed:定时回退登记后复核不能证明其
	// 在 pending——「变更前安排并确认可执行」不成立,变更拒绝(纪律 7,
	// 零网络效应:登记先于应用)。
	ReasonRollbackScheduleUnconfirmed = "NETWORK_ROLLBACK_SCHEDULE_UNCONFIRMED"
	// ReasonRollbackAlreadyExecuted:确认到达之前限时回退已经执行——
	// 变更已不成立,确认拒绝(冲突),台账如实结算。
	ReasonRollbackAlreadyExecuted = "NETWORK_ROLLBACK_ALREADY_EXECUTED"
	// ReasonRollbackStateUnproven:定时器的结局拿不到证据(不在 pending
	// 且无结局标记——重启丢 transient 单元/外部 stop)——结果不明,
	// 禁盲结算,先本机诊断。
	ReasonRollbackStateUnproven = "NETWORK_ROLLBACK_STATE_UNPROVEN"
)
