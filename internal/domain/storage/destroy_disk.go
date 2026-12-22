package storage

// destroy_disk.go — 销毁效应端口与销毁执行链（naslo-eh4,d3z.1 的物理
// 擦除缺口）。销毁 = 擦除绑定文件系统签名,使其回到「无主」态:既有 Destroy-
// Prechecker 是破坏性步骤前的核对闸（预检端口）;本文件在其后接破坏性
// 效应端口（helper disk.wipe 动作族的消费侧,装配见
// cmd/nasd(已退役,naslo-mht4)/storage_wiring.go 的 helperDestroyEffect）。
//
// 与 disk.format 族同构的契约（naslo-1pq 形态）:
//   - 请求必须携带闸核验过的目标证据（major:minor/serial/sizeBytes +
//     闸观察到的文件系统身份）——helper 作为独立 root 进程按本机只读
//     事实二次复核,证据不完整 = 盲擦除,适配层 typed 拒绝;
//   - 收据必须自带写后读回的事实（blkid 认账的签名缺席）——效应不自证
//     不收;secure erase（全盘覆写）不入族:小时级耗时与产品需求（退役
//     盘出库策略）双缺席,裁决记录见 helper disk.wipe 族头注。
//
// 目标锚裁决:销毁永远在同一 boot 会话内「预检→确认→执行」,引用词形
// 由装配从闸核验的同一会话证据渲染（/dev/block/<major:minor>）,产品面
// 从不持久化引用;身份锚是 boot 期 major:minor + rdev/容量独立复核
// （helper 门),不是跨重启稳定引用（那是纳管/创建面的词形需求）。
//
// 链序（与创建链同构:闸→效应→写后必观察→台账;不可逆擦除之后才结算
// 台账——拒绝/结果不明即零台账行,绝不把"可能擦了一半"的盘结算成已
// 释放空间）:
//
//	(0) 词形校验（全部在效应之前拒绝）
//	(1) 确认门:Confirm=false → typed 428（零效应;so9.5 reset 先例）
//	(2) 预检:DestroyPrechecker（新鲜观察+身份+外域引用+闸 DESTROY）
//	(2.5) 串行闸(naslo-3bcc):成员集设备键的进程内 try 占用——与创建/
//	    迁移/初始化链同一张装配闸,重叠设备集的跨链破坏性效应互斥
//	    (OPERATION_IN_PROGRESS;占用点依据见 SpaceDestroyer.Destroy)
//	(3) 决策锚复核:预览后世界变过 → typed 409（零效应;so9.5 同形）
//	(4) 卸载腿:APPLIED 挂载记录 detach（umount + 撤 fstab 条;busy =
//	    typed 拒绝零效应——本链绝不强制卸载运行中的服务,naslo-ljv）
//	(5) 擦除效应（恰好一次;残留占用在 helper 门被 TARGET_IN_USE
//	    typed 拒绝——例如外域自挂载,不在产品挂载台账内,本链不碰）
//	(6) 写后必观察:ScanInvalidator.ForceRefresh（naslo-w10 缝）→ 新鲜
//	    观察 → 水位线兜底 → 目标签名缺席确认
//	(7) 台账结算:PENDING 意图关闭/APPLIED 残余撤条 → ReleaseSpace
//	    （Managed→External,绑定行删除）→ 重读空间行
//
// 卸载语义裁决(naslo-ljv):qna 01 F9/C6/C7 与 architecture.md §5 只裁
// 决"从 NAS 移除(停止管理)与销毁底层存储严格分开",未立独立"卸载空间"
// 动词;挂载中的盘被 helper 擦除门挡下,故销毁链内先卸载(最小形态)——
// 卸载失败(busy)typed 拒绝、零效应,不发明"强制卸载运行中服务"语义。
// 失败重试的诚实边界:卸载腿已生效而擦除未落时,目标盘签名仍在而挂载
// 已退场,重试的预检按身份决策表 A1(对象在、挂载消失)typed 拒绝——
// 按"结果不明先观察"纪律,恢复条件是经挂载意图腿重新锚定视图根后再
// 显式重发,本链绝不盲重试。
//
// 端口（装配层注入;测试注入替身,构造期 fail-closed）:
//   - DestroyEffect:擦除效应（本文件）;
//   - FreshScanSource/ScanInvalidator/DeviceRefResolver:与创建链同一组
//     观察缝（create_disk.go）;
//   - DestroyPrechecker:既有预检闸（注入实例,不重建）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
)

// DestroyRequest 是销毁效应的输入。MajorMinor/Serial/SizeBytes 是安全闸
// 核验过的目标证据;FSUUID 是闸观察到的、将被清空的文件系统身份（请求
// 点名被销毁的身份,收据对着它证明缺席）。效应实现把它全程传入 helper,
// 后者在物理设备/占用门通过后、启动 wipefs 前以新鲜 blkid 观察与之精确
// 比对——同一 rdev/容量/serial 上的签名漂移 typed 拒绝、零擦除
// （naslo-n1wb 裁决 A;物理身份核验不能替代这道检查）。证据缺位 = 盲
// 擦除,效应实现必须在呼叫 helper 之前 typed 拒绝。json 标签(naslo-zq3u):
// 跨进程编排缝的效应腿 wire 形状单源(仅注解,零行为变更;FormatRequest
// 同款先例)。
type DestroyRequest struct {
	MajorMinor string `json:"majorMinor"`
	Serial     string `json:"serial"`
	SizeBytes  int64  `json:"sizeBytes"`
	FSUUID     string `json:"fsUuid"`
}

// DestroyReceipt 是销毁效应的收据:效应端口对自己结果的观察（写后必
// 观察的效应侧半）。Cleared=false = 效应没有自证,执行面拒绝收尾
// （typed INTERNAL,与创建链"收据无 FSUUID"同一裁决）。
type DestroyReceipt struct {
	DeviceRef string `json:"deviceRef"`
	Cleared   bool   `json:"cleared"`
}

// DestroyEffect 是销毁效应端口（特权 disk.wipe 动作的消费侧窄接口）。
// 实现必须三态诚实:失败且结果不明时返回 typed OPERATION_UNCERTAIN,
// 执行面原样上抛、绝不重试第二个效应（纪律 4/6）。签名擦除对空白盘是
// no-op,但重试仍非本族动词:世界已被改变后的自动重试没有调用方可观察
// 的锚点。
type DestroyEffect interface {
	WipeDevice(ctx context.Context, req DestroyRequest) (DestroyReceipt, error)
}

// DestroyPlan 是销毁预览:预检产出事实 + 决策锚。零写入（预检全部是
// 只读核对）;锚携带后续破坏性效应所需的世界快照。
type DestroyPlan struct {
	DestroyPrecheck
	// Anchor 是决策锚（sha256,对空间与目标盘/绑定身份的规范序摘要）:
	// Destroy 以它复核"操作员确认过的世界与现在这份是同一个"（so9.5
	// reset 的 preview→anchor→confirm 同形）。
	Anchor string
}

// DestroySpaceRequest 是销毁执行请求。Anchor 必须来自同一空间的
// Preview;Confirm=false 时 typed 428、零效应(销毁是最高危动词,确认
// 门不可绕过)。Actor 是发起销毁的会话主体(naslo-2ea0:擦除+结算的
// 审计行以它记 actor_id;api 面从会话门透传,空 = 无主体——审计行照落、
// actor_id NULL)。
type DestroySpaceRequest struct {
	SpaceUID string
	Anchor   string
	Confirm  bool
	Actor    string
}

// DestroyOutcome 是销毁链的产出事实（空间是重读后的台账行,不是内存
// 投影;ClearedFSUUID 是被两个独立观察面证明不在盘上的文件系统身份）。
type DestroyOutcome struct {
	Space Space
	// Receipt 是主目标（Members[0]）的效应收据（探针认账的签名缺席;
	// 单盘空间即唯一收据,与既有单目标消费方零漂移）。
	Receipt DestroyReceipt
	// ClearedFSUUID 是预检观察到的文件系统身份——效应后重观察证明它
	// 已不在盘上（收据证明 + 域级重观察,双面认账）。
	ClearedFSUUID string
	// Device 是效应后重观察到的主目标盘事实（签名缺席;写后必观察）。
	Device ObservedDevice
	// MemberReceipts 是聚合全体成员的效应收据（扫描序;单盘空间与
	// Receipt 单元素重合）。多设备文件系统（naslo-2bot）的每个成员都有
	// 自己的签名缺席证明——少一个成员的收据就是销毁不完整的台账证据。
	MemberReceipts []DestroyReceipt
}

// SpaceDestroyer 编排销毁链。全部端口在构造期 fail-closed（纪律 7:
// 能力不完整就拒绝,不静默降级）;stale（ScanInvalidator）与创建链同一
// 效应后重观察缝:没有它,擦除之后的重观察可能原样复用效应前的
// COMPLETE,「签名缺席」的确认就有陈旧世界可借（naslo-w10 的击穿路径）。
// gate 是创建族共享的进程内串行闸（naslo-3bcc）:销毁与创建/迁移/初始化
// 的互斥不再依赖「绑定行在擦除全程在场」的隐式事实,而是显式键占用。
type SpaceDestroyer struct {
	db      ControlDB
	scans   FreshScanSource
	destroy DestroyEffect
	stale   ScanInvalidator
	pre     *DestroyPrechecker
	mount   MountApplyOptions
	gate    *CreateSerialGate
}

// NewSpaceDestroyer 装配销毁器;端口缺席或挂载参数不完整是部署错误,
// typed 拒绝。gate 变参（naslo-3bcc）:不传 = 自带私有实例（单链互斥
// 不缺席）;显式传入 = 与创建族共享同一闸实例（装配层把销毁链接到一张
// 闸上,跨链重叠设备集互斥）;显式 nil 是部署错误。
func NewSpaceDestroyer(db ControlDB, scans FreshScanSource, destroy DestroyEffect,
	stale ScanInvalidator, pre *DestroyPrechecker, mount MountApplyOptions, gate ...*CreateSerialGate) (*SpaceDestroyer, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: space destroyer requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: space destroyer requires a fresh scan source")
	}
	if destroy == nil {
		return nil, errs.E(errs.CodeInternal, "storage: space destroyer requires a destroy effect")
	}
	if stale == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: space destroyer requires a scan invalidator; a post-wipe re-observation cannot be guaranteed without it")
	}
	if pre == nil {
		return nil, errs.E(errs.CodeInternal, "storage: space destroyer requires the destroy prechecker")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	serial, err := createGateOrOwn("space destroyer", gate)
	if err != nil {
		return nil, err
	}
	return &SpaceDestroyer{db: db, scans: scans, destroy: destroy, stale: stale, pre: pre, mount: mount, gate: serial}, nil
}

// SerialGate 暴露本销毁器持有的串行闸（装配观测缝,与创建族/迁移面
// 同款:装配钉测断言销毁面与 create 族共享同一实例）。
func (d *SpaceDestroyer) SerialGate() *CreateSerialGate { return d.gate }

// Preview 做销毁预览:零写入。产出预检事实与决策锚——锚是对「空间 +
// 目标盘 + 绑定身份」的规范序摘要;预览后这些事实中的任何一个变了
// （盘上签名、绑定强字段、目标盘身份）,锚复核必拒（409）。
func (d *SpaceDestroyer) Preview(ctx context.Context, spaceUID string) (DestroyPlan, error) {
	pre, err := d.pre.Precheck(ctx, spaceUID)
	if err != nil {
		return DestroyPlan{}, err
	}
	return DestroyPlan{DestroyPrecheck: pre, Anchor: destroyAnchor(spaceUID, pre)}, nil
}

// Destroy 执行销毁链。任何 typed 拒绝发生在效应之前时零效应零台账行;
// 效应已发生而写后必观察不认账时,OBSERVATION_STALE 原样上抛、台账零
// 行（结果不明,绝不结算）;台账结算段失败时物理擦除已落地,错误逐字
// 上抛（恢复路径:绑定可经独立的停止管理路径收回——擦除本身不受影响）。
func (d *SpaceDestroyer) Destroy(ctx context.Context, req DestroySpaceRequest) (DestroyOutcome, error) {
	// (0) 词形:全部在效应之前拒绝（SCHEMA_INVALID 是调用方错误）。
	if strings.TrimSpace(req.SpaceUID) == "" {
		return DestroyOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"destroy requires the space identity", "field", "spaceUID")
	}
	if req.Anchor == "" {
		return DestroyOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"destroy requires the previewed anchor as the decision anchor", "field", "anchor")
	}
	// (1) 确认门:销毁清除绑定文件系统成员的签名,无确认 typed 拒绝（428）,
	//     零效应（so9.5 reset 先例:危险动词的确认门不可绕过）。
	if !req.Confirm {
		return DestroyOutcome{}, errs.E(errs.CodePreconditionRequired,
			"destroy clears the verified filesystem signatures and requires explicit confirmation",
			"action", "destroy", "confirm", "required")
	}
	// (1.5) 在途尝试分流(naslo-8dct.13):RUNNING 尝试行 = 上次链起跑时
	//       效应前落行的持久授权。普通预检对已越过卸载边界的部分销毁态
	//       按身份决策表 A1(对象在、挂载消失)typed NOT_FOUND 拒绝——
	//       续作按行内身份钉幂等推进(认账跳过已清成员/观察补认丢失进度/
	//       对残留成员续跑),钉不匹配 typed 拒绝,无盲重试。
	if attempt, found, err := openDestroyAttempt(ctx, d.db, req.SpaceUID); err != nil {
		return DestroyOutcome{}, err
	} else if found {
		return d.resumeDestroy(ctx, req, attempt)
	}
	// (2) 预检（新鲜观察 + 绑定身份 VERIFIED + 外域引用 + 闸 DESTROY,
	//     豁免本空间自己的行）:拒绝即零效应。
	pre, err := d.pre.Precheck(ctx, req.SpaceUID)
	if err != nil {
		return DestroyOutcome{}, err
	}
	// (2.5) 串行闸（naslo-3bcc）:成员集设备键的进程内 try 占用,与创建/
	//     迁移/初始化链同一张装配闸。占用点在预检之后是结构性的,不是
	//     偷懒:销毁的目标键（成员 major:minor）只存在于闸运行所依据的
	//     同一笔观察里,而产品面从不持久化设备引用（目标锚裁决,文件头）
	//     ——创建族的「词形之后、观察消费之前占用」对销毁链不可达,键
	//     在成员集结算的这一刻才成为可知。被拒者比创建族多付一次预检
	//     观察,换来的是同一核心保证:重叠设备集上跨链的破坏性效应
	//     （wipe vs mkfs/聚合/分区表）互斥,后到者 typed
	//     OPERATION_IN_PROGRESS、零卸载、零擦除、零台账。修前的互斥只
	//     由「绑定行在擦除全程在场」间接保证（预检依赖绑定行、闸键跟着
	//     绑定行走）,绑定行语义一变即失去——现在互斥是显式键占用。键在
	//     整段卸载/擦除/结算期间持有,链出口释放（含 panic 路径）;前一
	//     请求结束后的串行重放不受影响（create_gate.go 同款）。
	memberKeys := make([]string, 0, len(pre.Members))
	for _, member := range pre.Members {
		memberKeys = append(memberKeys, member.MajorMinor)
	}
	releaseGate, err := d.gate.Acquire(memberKeys)
	if err != nil {
		return DestroyOutcome{}, err
	}
	defer releaseGate()
	// (3) 决策锚复核:操作员确认过的世界与现在这份必须是同一个（so9.5
	//     同形;锚在预检重跑之上重新计算——预览后任何被锚覆盖的事实
	//     变过都是 409）。
	if got := destroyAnchor(req.SpaceUID, pre); got != req.Anchor {
		return DestroyOutcome{}, errs.E(errs.CodeVersionConflict,
			"the destroy target changed since the preview was approved; re-preview required",
			"spaceUID", req.SpaceUID, "device", pre.Device.MajorMinor)
	}
	// (3.5) 效应前落行(naslo-8dct.13):持久授权(锚)+ 绑定身份(FsUUID)
	//       + 成员身份钉(members_json)。一切效应(卸载腿起)之前写入;
	//       此后任何失败/崩溃留下 RUNNING 行 = 下次 Destroy 的重入面。
	//       拒绝腿(0-3)全部在本行之前,零行零写。
	attemptID, err := insertDestroyAttempt(ctx, d.db, req.SpaceUID, req.Anchor, pre)
	if err != nil {
		return DestroyOutcome{}, err
	}
	// (4) 卸载腿(naslo-ljv):挂载中的盘在擦除效应的 helper 门被
	//     TARGET_IN_USE typed 拒绝——产品销毁链先解除自己的挂载占用
	//     (umount + 撤 fstab 条,APPLIED 记录),busy 如实 typed 拒绝、
	//     零效应;本链绝不强制卸载。聚合成员集随腿交予挂载探针
	//     (naslo-2bot):多设备文件系统的挂载行是匿名设备号,单成员
	//     rdev 匹配带竞态,挂载证据按「记录设备 ∪ 成员集」判定。
	if err := d.detachMountedRecords(ctx, req.SpaceUID, pre.Members); err != nil {
		return DestroyOutcome{}, err
	}
	// (5) 擦除效应(闸放行后恰好一次,逐成员;失败逐字上抛,零台账行)。
	//     证据取闸运行所依据的最新观察——闸已确证每个成员在场且身份一致
	//     (同一 fs uuid 的成员集),这些事实就是 helper 侧二次核验的锚。
	//     多设备文件系统(naslo-2bot)的每个承载成员都携带被绑定文件系统
	//     的签名:只擦主目标会让兄弟成员保留签名,销毁不完整,下一次创建
	//     被空盘闸诚实拒绝——擦除作用域照预检的成员集结算。
	//     卸载腿之后本产品的挂载占用已退场;台账之外的自挂载仍会被
	//     helper 门拒绝(TARGET_IN_USE,零效应)。
	receipts := make([]DestroyReceipt, 0, len(pre.Members))
	wiped := make([]string, 0, len(pre.Members))
	for _, member := range pre.Members {
		receipt, err := d.destroy.WipeDevice(ctx, DestroyRequest{
			MajorMinor: member.MajorMinor,
			Serial:     member.Serial,
			SizeBytes:  member.SizeBytes,
			FSUUID:     member.UUID,
		})
		if err != nil {
			return DestroyOutcome{}, fmt.Errorf("storage: wipe %s: %w", member.MajorMinor, err)
		}
		if !receipt.Cleared {
			return DestroyOutcome{}, errs.E(errs.CodeInternal,
				"destroy effect did not report the signature-absence confirmation; refusing to settle on an unobserved receipt",
				"device", member.MajorMinor)
		}
		// 逐成员认账(naslo-8dct.13):收据核验后即时追加 wiped_json
		// (CAS on RUNNING)——后续成员失败时已清进度持久在场。
		wiped = append(wiped, member.MajorMinor)
		if err := recordDestroyMemberWiped(ctx, d.db, attemptID, wiped); err != nil {
			return DestroyOutcome{}, err
		}
		receipts = append(receipts, receipt)
	}
	// (6) 写后必观察:效应已改变世界——先经 ScanInvalidator 宣告既有观察
	//     全部退休（naslo-w10 缝）,再取新鲜观察。水位线同时是域级兜底钉:
	//     拿到的观察若采集不晚于水位线,一律 typed 拒——「复用效应前观察」
	//     证明签名的路径全部堵死。
	watermark := d.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return DestroyOutcome{}, err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return DestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-wipe observation was not collected after the wipe effect (waterline %s); the pre-effect world cannot confirm the destruction of device %s",
			watermark.Format(time.RFC3339), pre.Device.MajorMinor)
	}
	// 刚被擦除的签名同样要经 udev 传播窗才从 lsblk 的身份列退场(settle
	// 只保证已排队事件处理完):第一笔不认账时在有界窗口内重观察(每笔都
	// 是真实的 settle+重读),窗口耗尽仍不认账才按结果不明拒绝——效应已
	// 发生,诚实上报,绝不重试第二个效应(纪律 4/6)。签名缺席按聚合全体
	// 成员结算(naslo-2bot):任一成员仍带签名就是销毁不完整,绝不放行。
	allMembersBlank := func(s *CommittedScan) bool {
		for _, member := range pre.Members {
			m, found := findDeviceRow(s, member.MajorMinor)
			if !found || m.UUID != "" || m.Fstype != "" {
				return false
			}
		}
		return true
	}
	scan2, confirmed, err := confirmPostEffectScan(ctx, d.scans, d.stale, scan2, allMembersBlank)
	if err != nil {
		return DestroyOutcome{}, err
	}
	if !confirmed {
		return DestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-wipe observation does not confirm the signature absence on every member of the aggregate (%d member(s) bound by fs uuid %s); refusing to settle an uncertain effect",
			len(pre.Members), pre.Binding.FsUUID)
	}
	device2, _, _ := findJudgedDevice(scan2, pre.Device.MajorMinor)
	// (7) 台账结算（效应之后;本段之前的任何拒绝都零台账行）:空间名下
	//     残余挂载意图退役（PENDING 关闭;APPLIED 残余撤条——卸载腿已
	//     处理正常路径,这里兜并发/边界）,随后 ReleaseSpace 停止管理
	//     （CAS;Managed→External + 绑定行删除）。空间行原样保留（删除
	//     资源 ≠ 删除数据:空间行的消亡是独立的删除动词,不随销毁级联）。
	if err := d.retireMountRecords(ctx, req.SpaceUID); err != nil {
		return DestroyOutcome{}, err
	}
	// 台账结算随事务落 storage.destroy 审计行(naslo-2ea0:actor=会话
	// 主体,擦除收据事实进 details;audit_tx.go)。审计写失败=本事务回滚
	// ——空间保持 Managed、绑定保留,结果不明的诚实形态(盘已擦,重试
	// 预检按身份决策表拒绝,恢复走独立停止管理路径)。尝试行随同一事务
	// 落 SETTLED(naslo-8dct.13:授权与结算原子,行已非 RUNNING = typed
	// 冲突回滚)。
	members := make([]string, 0, len(pre.Members))
	for _, m := range pre.Members {
		members = append(members, m.MajorMinor)
	}
	if err := ReleaseSpace(ctx, d.db, req.SpaceUID, pre.Space.EntityVersion, WithSpaceAudit(SpaceAuditFact{
		Actor: req.Actor,
		Details: map[string]string{
			"device":  pre.Device.MajorMinor,
			"fs_uuid": pre.Binding.FsUUID,
			"members": strings.Join(members, ","),
			"attempt": attemptID,
		},
	}), WithDestroyAttemptSettlement(attemptID)); err != nil {
		return DestroyOutcome{}, err
	}
	// (8) 重读落账后的空间行（写后必观察:outcome 携带台账事实）。
	final, err := GetSpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		return DestroyOutcome{}, err
	}
	return DestroyOutcome{
		Space:          final,
		Receipt:        receipts[0],
		ClearedFSUUID:  pre.Binding.FsUUID,
		Device:         device2,
		MemberReceipts: receipts,
	}, nil
}

// resumeDestroy 是 RUNNING 尝试行的续作腿(naslo-8dct.13;Destroy 的
// (1.5) 分流入口)。链序与正常链同构,身份面换轨:预检的身份决策表对
// 已越过卸载边界的部分销毁态按 A1 typed 拒绝——续作的授权与成员身份
// 来自尝试行的持久钉(效应前落行的 anchor/FsUUID/members_json),不
// 来自新预检。任何 typed 拒绝 = 行保持 RUNNING + 零台账写(无盲重试)。
//
//	(R1) 台账身份钉:空间在且 Managed;绑定在且 FsUUID==行钉;请求锚
//	     ==行锚(持久授权的词形回查,失配 409 与正常链同语义)。
//	(R2) 串行闸:行钉成员集设备键 try 占用(与正常链同一张装配闸)。
//	(R3) 卸载腿幂等重放:只有 APPLIED 记录有效应活(REMOVED 记录跳过;
//	     探针无证据跳 umount——与正常链同一 DetachMount 动词,崩溃窗
//	     落在卸载之前的续作在此补齐)。
//	(R4) 新鲜观察 + 逐成员裁决(进度是缓存,观察是事实;v066 注释同源):
//	     wiped_json ∋ 键 → 认账跳过(收据持久在场,不重擦);
//	     成员行缺席 → typed 拒绝(作用域不可观察,擦除无从核证);
//	     身份钉失配(serial/size) → typed DEVICE_IDENTITY_MISMATCH;
//	     行空白(签名缺席) → 观察补认:崩溃窗丢失的进度按空白世界
//	       权威认账,零效应;
//	     行携带绑定 fs uuid → 续跑擦除(证据 = 身份钉 + 绑定 FsUUID,
//	       helper 写前匹配腿对着它核验)→ 收据核验 → 认账;
//	     行携带外来签名 → typed 拒绝(授权目标已换世界)。
//	(R5) 写后必观察:全体钉成员空白(水位线 + 有界传播窗,正常链同款)。
//	(R6) 结算:残余挂载意图退役 + ReleaseSpace(审计 + 尝试行 SettleCAS
//	     同事务——行与空间 External/绑定删除原子)。
//	(R7) 重读空间行。
func (d *SpaceDestroyer) resumeDestroy(ctx context.Context, req DestroySpaceRequest, attempt destroyAttempt) (DestroyOutcome, error) {
	// (R1) 台账身份钉:持久授权对当前台账的回查。
	space, err := GetSpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		return DestroyOutcome{}, err
	}
	if space.Management != ManagementManaged {
		return DestroyOutcome{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: resuming a destroy requires a managed space", req.SpaceUID, space.Management),
			"uid", req.SpaceUID, "management", space.Management)
	}
	binding, err := GetBinding(ctx, d.db, req.SpaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return DestroyOutcome{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no backend binding: the open destroy attempt outlived its ledger", req.SpaceUID),
				"uid", req.SpaceUID)
		}
		return DestroyOutcome{}, err
	}
	if binding.FsUUID != attempt.FsUUID {
		return DestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("destroy resume: space %s is bound to fs uuid %s, not the attempt pin %s; the durable authorization does not cover this binding",
				req.SpaceUID, binding.FsUUID, attempt.FsUUID),
			"reason", ReasonGateIdentityFieldsChanged, "expected", attempt.FsUUID, "observed", binding.FsUUID)
	}
	if req.Anchor != attempt.Anchor {
		return DestroyOutcome{}, errs.E(errs.CodeVersionConflict,
			"the resume anchor does not match the durable authorization of the open destroy attempt; the approved world and this continuation differ",
			"spaceUID", req.SpaceUID, "attempt", attempt.UID)
	}
	// (R2) 串行闸(正常链同款:键在整段续作期间持有,链出口释放)。
	memberKeys := make([]string, 0, len(attempt.Members))
	for _, pin := range attempt.Members {
		memberKeys = append(memberKeys, pin.MajorMinor)
	}
	releaseGate, err := d.gate.Acquire(memberKeys)
	if err != nil {
		return DestroyOutcome{}, err
	}
	defer releaseGate()
	// (R3) 卸载腿幂等重放:成员引用按正常链的 boot 期证据词形渲染
	// (/dev/block/<major:minor>,coMountedRefs 只消费设备号)。
	memberRows := make([]ObservedDevice, 0, len(attempt.Members))
	for _, pin := range attempt.Members {
		memberRows = append(memberRows, ObservedDevice{MajorMinor: pin.MajorMinor})
	}
	if err := d.detachMountedRecords(ctx, req.SpaceUID, memberRows); err != nil {
		return DestroyOutcome{}, err
	}
	// (R4) 新鲜观察 + 逐成员裁决。
	scan, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return DestroyOutcome{}, err
	}
	acknowledged := make(map[string]bool, len(attempt.Wiped))
	for _, key := range attempt.Wiped {
		acknowledged[key] = true
	}
	wiped := append([]string(nil), attempt.Wiped...)
	var receipts []DestroyReceipt
	for _, pin := range attempt.Members {
		if acknowledged[pin.MajorMinor] {
			continue // 已认账:擦除收据持久在场,绝不重擦(幂等续跑)。
		}
		row, found := findDeviceRow(scan, pin.MajorMinor)
		if !found {
			return DestroyOutcome{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
				"destroy resume: member %s of the durable attempt is absent from complete observation; the erasure scope cannot be proven",
				pin.MajorMinor)
		}
		if !memberPinMatches(pin, row) {
			return DestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("destroy resume: member %s answers serial=%q size=%d, not the attempt pin (serial=%q size=%d); the disk behind the erasure scope changed",
					pin.MajorMinor, row.Serial, row.SizeBytes, pin.Serial, pin.SizeBytes),
				"reason", ReasonGateIdentityFieldsChanged, "device", pin.MajorMinor)
		}
		switch {
		case row.UUID == "" && row.Fstype == "":
			// 观察补认:效应收据在崩溃窗丢失时,空白世界是权威(零效应)。
		case row.UUID == attempt.FsUUID:
			receipt, werr := d.destroy.WipeDevice(ctx, DestroyRequest{
				MajorMinor: pin.MajorMinor,
				Serial:     pin.Serial,
				SizeBytes:  pin.SizeBytes,
				FSUUID:     attempt.FsUUID,
			})
			if werr != nil {
				return DestroyOutcome{}, fmt.Errorf("storage: resume wipe %s: %w", pin.MajorMinor, werr)
			}
			if !receipt.Cleared {
				return DestroyOutcome{}, errs.E(errs.CodeInternal,
					"destroy resume wipe did not report the signature-absence confirmation; refusing to settle on an unobserved receipt",
					"device", pin.MajorMinor)
			}
			receipts = append(receipts, receipt)
		default:
			return DestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("destroy resume: member %s carries fs uuid %q, not the bound %q; the authorized target changed under the attempt",
					pin.MajorMinor, row.UUID, attempt.FsUUID),
				"reason", ReasonGateIdentityFieldsChanged, "device", pin.MajorMinor)
		}
		wiped = append(wiped, pin.MajorMinor)
		if err := recordDestroyMemberWiped(ctx, d.db, attempt.UID, wiped); err != nil {
			return DestroyOutcome{}, err
		}
	}
	// (R5) 写后必观察(正常链同款:水位线兜底 + 有界传播窗重观察)。
	watermark := d.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return DestroyOutcome{}, err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return DestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-resume observation was not collected after the effects (waterline %s); the pre-effect world cannot confirm the member signature absence",
			watermark.Format(time.RFC3339))
	}
	allPinsBlank := func(s *CommittedScan) bool {
		for _, pin := range attempt.Members {
			m, found := findDeviceRow(s, pin.MajorMinor)
			if !found || m.UUID != "" || m.Fstype != "" {
				return false
			}
		}
		return true
	}
	scan2, confirmed, err := confirmPostEffectScan(ctx, d.scans, d.stale, scan2, allPinsBlank)
	if err != nil {
		return DestroyOutcome{}, err
	}
	if !confirmed {
		return DestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-resume observation does not confirm the signature absence on every member of the durable attempt (%d member(s) of fs %s); refusing to settle an uncertain effect",
			len(attempt.Members), attempt.FsUUID)
	}
	device2, _ := findDeviceRow(scan2, attempt.Members[0].MajorMinor)
	// (R6) 结算:残余挂载意图退役 + ReleaseSpace(审计 + SettleCAS 同事务)。
	if err := d.retireMountRecords(ctx, req.SpaceUID); err != nil {
		return DestroyOutcome{}, err
	}
	if err := ReleaseSpace(ctx, d.db, req.SpaceUID, space.EntityVersion, WithSpaceAudit(SpaceAuditFact{
		Actor: req.Actor,
		Details: map[string]string{
			"device":  attempt.Members[0].MajorMinor,
			"fs_uuid": attempt.FsUUID,
			"members": strings.Join(memberKeys, ","),
			"attempt": attempt.UID,
			"resumed": "true",
		},
	}), WithDestroyAttemptSettlement(attempt.UID)); err != nil {
		return DestroyOutcome{}, err
	}
	// (R7) 重读落账后的空间行(写后必观察:outcome 携带台账事实)。
	final, err := GetSpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		return DestroyOutcome{}, err
	}
	// 零新效应的续作(进度全在崩溃窗前认账)没有新收据可携带:主收据
	// 按 (R5) 的观察事实合成(全体成员空白已确认——观察即证明)。
	receipt := DestroyReceipt{DeviceRef: "/dev/block/" + attempt.Members[0].MajorMinor, Cleared: true}
	if len(receipts) > 0 {
		receipt = receipts[0]
	}
	return DestroyOutcome{
		Space:          final,
		Receipt:        receipt,
		ClearedFSUUID:  attempt.FsUUID,
		Device:         device2,
		MemberReceipts: receipts,
	}, nil
}

// detachMountedRecords 在擦除效应之前退役空间名下已落地的挂载
// (naslo-ljv 卸载腿):APPLIED 记录走 DetachMount(mount.remove 卸载
// 效应 + fstab.remove + 终态 CAS)。umount busy = typed 拒绝、零效应
// ——盘还在挂载中,擦除门(TARGET_IN_USE)本来就会拒,提前拒绝把失败
// 落在任何破坏性步骤之前。PENDING 记录零宿主足迹,留在效应后的台账
// 结算段关闭(AbandonMount,零效应)。members 是预检结算的聚合成员集
// (naslo-2bot):随腿交予挂载探针的 coMountedRefs——多设备文件系统的
// 挂载行是匿名设备号,by-uuid 引用按 udev 事件序指向任意成员,挂载证据
// 按「记录设备 ∪ 成员集」判定(SettleMount 创建链同形状)。成员引用按
// 销毁链的 boot 期证据渲染(/dev/block/<major:minor>,与擦除效应的
// 设备引用词形同一来源:装配层 wipeDeviceRef 渲染同一词形;销毁永远在
// 同一 boot 会话内「预检→确认→执行」,从不持久化引用)。
func (d *SpaceDestroyer) detachMountedRecords(ctx context.Context, spaceUID string, members []ObservedDevice) error {
	memberRefs := make([]string, 0, len(members))
	for _, member := range members {
		memberRefs = append(memberRefs, "/dev/block/"+member.MajorMinor)
	}
	records, err := ListMountRecords(ctx, d.db)
	if err != nil {
		return err
	}
	for _, rec := range records {
		if rec.SpaceID != spaceUID || rec.State != MountStateApplied {
			continue
		}
		if _, err := DetachMount(ctx, d.db, rec.UID, d.mount, memberRefs...); err != nil {
			return err
		}
	}
	return nil
}

// retireMountRecords 退役空间名下的残余挂载意图(效应后的台账结算段;
// 既有领域面编排,零重建):PENDING 走 fstab 内容核对(naslo-vxb3)——
// AbandonMount 的「fstab 从未被触碰」前提在 fstab.add 应答丢失窗
// (UNCERTAIN)里可能是假的,行在场即改走撤条路径(RetirePendingMount,
// 无主行不留给每次 boot 自动挂载);行缺席才零效应 AbandonMount。
// APPLIED 残余(卸载腿之后并发落地的边界)走 RemoveMount 撤条兜底;
// REMOVED 是终态死信,跳过。物理卸载在卸载腿已完成:走到本段的
// APPLIED 残余不再补 umount(挂载态已由 helper 擦除门核验),只撤
// NAS 自己的 fstab 足迹。
func (d *SpaceDestroyer) retireMountRecords(ctx context.Context, spaceUID string) error {
	records, err := ListMountRecords(ctx, d.db)
	if err != nil {
		return err
	}
	for _, rec := range records {
		if rec.SpaceID != spaceUID {
			continue
		}
		switch rec.State {
		case MountStateApplied:
			if _, _, err := RemoveMount(ctx, d.db, rec.UID, d.mount); err != nil {
				return err
			}
		case MountStatePending:
			// fstab 内容核对(行在场即改走撤条路径):fstab 读不出 =
			// 观察通道失灵,typed 上抛(fail-closed——此时台账结算段
			// 失败与既有形态一致:物理擦除已落地,错误逐字上抛,残余
			// PENDING 由 boot 对账腿收口)。
			linePresent, err := observeFstabHasEntry(ctx, d.mount, rec)
			if err != nil {
				return err
			}
			if linePresent {
				if _, _, err := RetirePendingMount(ctx, d.db, rec.UID, d.mount); err != nil {
					return err
				}
			} else if _, err := AbandonMount(ctx, d.db, rec.UID); err != nil {
				return err
			}
		default: // REMOVED 是终态死信,不是开放意图
			continue
		}
	}
	return nil
}

// destroyAnchor 计算销毁决策锚:对「空间 + 目标盘身份 + 绑定强字段 +
// 访问位置 + 聚合成员集」的规范序 sha256(so9.5 的库 digest 锚同一把尺子:
// 预览交付,执行复核,失配 409)。锚覆盖的事实 = 销毁授权的世界快照;
// 成员集在册(naslo-2bot):预览确认的作用域是整个被绑定文件系统,预览
// 与执行之间成员增减(盘被加入/移出聚合)是作用域漂移,同锚复核拒绝。
// 成员按 major:minor 规范序入摘要(与扫描序解耦——同一世界不得因观察
// 枚举顺序漂移而假性失配)。
func destroyAnchor(spaceUID string, pre DestroyPrecheck) string {
	members := make([]string, 0, len(pre.Members))
	for _, m := range pre.Members {
		members = append(members, m.MajorMinor)
	}
	sort.Strings(members)
	h := sha256.New()
	fmt.Fprintf(h,
		"naslo-destroy-anchor-v2\x00space=%s\x00device=%s\x00observedfs=%s\x00fsuuid=%s\x00wwn=%s\x00serial=%s\x00size=%d\x00path=%s\x00members=%s",
		spaceUID,
		pre.Device.MajorMinor, pre.Device.UUID,
		pre.Binding.FsUUID, pre.Binding.WWN, pre.Binding.Serial,
		pre.Device.SizeBytes, pre.Binding.Path, strings.Join(members, ","))
	return hex.EncodeToString(h.Sum(nil))
}
