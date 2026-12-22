package storage

// destroy_zfs.go — ZFS 池空间的销毁链(naslo-yoj9,基于 v070
// storage_zfs_pool_records 台账)。与块设备销毁链(destroy_disk.go)同一
// 法系,身份面与作用域面换轨到 zfs 原生世界:
//
//   - 身份 = 池 GUID 重验(Provider 读回),不是扫描世界的 UUID 匹配。
//     绑定 FsUUID 与记录 PoolGUID 都是 zpool get -p guid 的十进制词
//     (创建链收据,VM 轮 leg2 逐字);扫描侧 zfs_member 行的 UUID 与
//     该词形的等价性无逐字实机样本(创建链写后必观察同款裁决——不比对
//     lsblk UUID 与十进制 GUID),销毁预检绝不建立在未钉死的词形等价
//     上:名字是寻址,GUID 才是身份。
//   - 作用域 = 池自身的成员表(zpool status -j 的 disk vdev path,
//     Provider 面递归解析,实机逐字 golden 钉测),经稳定引用解析回
//     扫描行;擦除证据 = 成员分区行自带的 zfs_member 签名与 UUID(helper
//     写前匹配腿对着它核验)。
//
// 链序(与 destroy_disk.go 同构;差异逐条注明):
//
//	(0) 词形校验(效应前全部拒绝)
//	(1) 确认门:Confirm=false → typed 428(零效应)
//	(2) 预检:空间/绑定/记录自洽 + 池 GUID 重验 + 成员表解析 +
//	    系统盘闭包拒绝 + 外域引用问询
//	(2.5) 串行闸:成员分区键的进程内 try 占用(与 create/迁移/初始化/
//	    块设备销毁同一张装配闸)
//	(3) 决策锚复核:预览后世界变过 → typed 409(零效应)
//	(4) 池销毁效应(zpool destroy,ConfirmGUID 携台账 GUID;无 -f;
//	    busy 数据集的拒绝是内核的诚实回答,typed 透传——本链无独立
//	    卸载腿:zfs 挂载不走 fstab 台账,zpool destroy 自带卸载)
//	(5) 成员擦除效应(恰好一次,逐成员分区:helper disk.wipe 携预检
//	    观察到的 zfs_member UUID 证据)
//	(6) 写后必观察:ScanInvalidator 水位线 → 新鲜观察 → 每成员分区行
//	    签名缺席确认(udev 传播窗有界重试,效应从不重试)
//	(7) 台账收口:ReleaseSpace(Managed→External + 绑定行删除 +
//	    zfs 记录行退役,同一事务 + storage.destroy 审计行)
//	(8) 重读空间行(outcome 携台账事实)
//
// 与块设备链的诚实分歧(写明,不静默):
//   - 不跑 CheckDestructiveTargetVerdict 的 UUID 匹配腿(词形等价未钉
//     死,见上);系统盘保护改由成员闭包的候选判定(SYSTEM)承担;
//     NAS 侧引用腿(CollectReferenceHits:绑定/活跃挂载/导入/在途迁移,
//     豁免本空间自己的行)已补跑(naslo-j5r3)——不跑的是闸的整盘身份
//     匹配面,不是引用面;
//   - 无 fstab 卸载腿:zfs 数据集挂载是 canmount=noauto 下的显式原生动
//     词,不在 mount_records 台账,zpool destroy 自带;
//   - export 腿(zpool export)与 boot 对账腿(cachefile 导入 + 显式
//     挂载恢复)不在本链:产品语义未裁决/独立需求,另票登记。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ZFSPoolDestroyEffect 是池销毁效应的域面请求(Provider 适配层翻译为
// zpool destroy;ConfirmGUID 是决策锚半边——名字寻址,GUID 身份)。
type ZFSPoolDestroyEffect struct {
	PoolName    string
	ConfirmGUID string
}

// ZFSPoolDestroyReceipt 是池销毁效应的收据(Provider gone 复核后的
// 读回事实:被销毁的池身份必须就是确认过的那个)。
type ZFSPoolDestroyReceipt struct {
	Name          string
	DestroyedGUID string
}

// ZFSPoolOps 是 zfs 销毁链消费的 Provider 动词面(窄端口;装配注入
// providers/zfs 适配,测试注入替身)。三个动词都必须三态诚实。
type ZFSPoolOps interface {
	// ReadPoolGUID 按池名读池身份(预检的身份重验半边)。
	ReadPoolGUID(ctx context.Context, name string) (string, error)
	// PoolMemberPaths 读池成员盘的稳定引用(销毁作用域证据)。
	PoolMemberPaths(ctx context.Context, name string) ([]string, error)
	// DestroyPool 销毁池(显式确认;自带串行/身份重核/原生安静核/gone
	// 复核——Provider 面 ops.go DestroyPool 法系)。
	DestroyPool(ctx context.Context, req ZFSPoolDestroyEffect) (ZFSPoolDestroyReceipt, error)
}

// StableDeviceRefResolver 把一条稳定设备引用(by-id/by-path)解析回
// boot 期 major:minor(池成员表说引用,擦除世界说 major:minor;装配
// 注入 rdev 解析,测试注入替身)。
type StableDeviceRefResolver interface {
	ResolveDeviceRef(ctx context.Context, ref string) (string, error)
}

// ZFSDestroyPrecheck 是 zfs 销毁预检的产出事实。
type ZFSDestroyPrecheck struct {
	Space   Space
	Binding Binding
	Record  ZFSRecord
	// GUIDReadback 是预检时刻按记录池名读回的池 GUID(必须与台账
	// GUID 逐字相等——名字同≠身份同)。
	GUIDReadback string
	// Members 是成员分区行(观察面证据;来自池成员表的稳定引用经
	// rdev 解析对齐到扫描行,行必须自带 zfs_member 签名——擦除作用
	// 与 helper 写前匹配的证据基座)。
	Members []ObservedDevice
	// MemberRefs 是与 Members 同序的稳定引用(审计与锚的事实)。
	MemberRefs []string
}

// ZFSDestroyPlan 是 zfs 销毁预览:预检事实 + 决策锚(零写入)。
type ZFSDestroyPlan struct {
	ZFSDestroyPrecheck
	Anchor string
}

// ZFSDestroySpaceRequest 是 zfs 销毁执行请求(锚+确认门,块设备销毁
// 同形;Actor 记审计行)。
type ZFSDestroySpaceRequest struct {
	SpaceUID string
	Anchor   string
	Confirm  bool
	Actor    string
}

// ZFSDestroyOutcome 是 zfs 销毁链的产出事实(空间是重读后的台账行;
// 成员收据是逐分区的签名缺席证明——少一个成员就是不完整销毁)。
type ZFSDestroyOutcome struct {
	Space         Space
	DestroyedGUID string
	ClearedFSUUID string
	// Device 是效应后重观察到的首成员分区行(签名缺席;写后必观察)。
	Device         ObservedDevice
	Receipt        DestroyReceipt
	MemberReceipts []DestroyReceipt
}

// ZFSSpaceDestroyer 编排 zfs 池空间的销毁链。端口构造期 fail-closed
// (纪律 7);串行闸与 create 族共享同一实例(装配层接线)。
type ZFSSpaceDestroyer struct {
	db      ControlDB
	scans   FreshScanSource
	pools   ZFSPoolOps
	refs    StableDeviceRefResolver
	wipe    DestroyEffect
	stale   ScanInvalidator
	foreign ForeignReferenceSource
	gate    *CreateSerialGate
}

// NewZFSSpaceDestroyer 装配 zfs 销毁器;端口缺席是部署错误,typed 拒绝。
// gate 变参与 NewSpaceDestroyer 同规(不传 = 自带私有实例)。
func NewZFSSpaceDestroyer(db ControlDB, scans FreshScanSource, pools ZFSPoolOps,
	refs StableDeviceRefResolver, wipe DestroyEffect, stale ScanInvalidator,
	foreign ForeignReferenceSource, gate ...*CreateSerialGate) (*ZFSSpaceDestroyer, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: zfs destroyer requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: zfs destroyer requires a fresh scan source")
	}
	if pools == nil {
		return nil, errs.E(errs.CodeInternal, "storage: zfs destroyer requires the zfs pool ops")
	}
	if refs == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: zfs destroyer requires a stable device ref resolver; the pool member table speaks refs, the erasure world speaks major:minor")
	}
	if wipe == nil {
		return nil, errs.E(errs.CodeInternal, "storage: zfs destroyer requires a destroy effect")
	}
	if stale == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: zfs destroyer requires a scan invalidator; a post-wipe re-observation cannot be guaranteed without it")
	}
	if foreign == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: zfs destroyer requires a foreign reference source; unseen domains are not empty domains")
	}
	serial, err := createGateOrOwn("zfs space destroyer", gate)
	if err != nil {
		return nil, err
	}
	return &ZFSSpaceDestroyer{db: db, scans: scans, pools: pools, refs: refs,
		wipe: wipe, stale: stale, foreign: foreign, gate: serial}, nil
}

// SerialGate 暴露串行闸(装配钉测缝)。
func (d *ZFSSpaceDestroyer) SerialGate() *CreateSerialGate { return d.gate }

// Preview 做销毁预览:零写入,产出预检事实与决策锚。
func (d *ZFSSpaceDestroyer) Preview(ctx context.Context, spaceUID string) (ZFSDestroyPlan, error) {
	pre, err := d.precheck(ctx, spaceUID)
	if err != nil {
		return ZFSDestroyPlan{}, err
	}
	return ZFSDestroyPlan{ZFSDestroyPrecheck: pre, Anchor: zfsDestroyAnchor(spaceUID, pre)}, nil
}

// precheck 是执行前的最后核对闸:台账自洽 → 池 GUID 重验 → 成员表解析
// 对齐扫描行 → 系统盘闭包拒绝 → 外域引用问询。
func (d *ZFSSpaceDestroyer) precheck(ctx context.Context, spaceUID string) (ZFSDestroyPrecheck, error) {
	space, err := GetSpace(ctx, d.db, spaceUID)
	if err != nil {
		return ZFSDestroyPrecheck{}, err
	}
	binding, err := GetBinding(ctx, d.db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSDestroyPrecheck{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no backend binding: nothing to destroy", spaceUID),
				"uid", spaceUID)
		}
		return ZFSDestroyPrecheck{}, err
	}
	if space.Management != ManagementManaged {
		return ZFSDestroyPrecheck{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: destroying requires a managed space", spaceUID, space.Management),
			"uid", spaceUID, "management", space.Management)
	}
	if binding.Provider != BackendZFS {
		return ZFSDestroyPrecheck{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("space %s is a %s space: the zfs destroy chain owns zfs pool spaces only", spaceUID, binding.Provider),
			"uid", spaceUID, "provider", binding.Provider)
	}
	record, err := getZFSRecordBySpace(ctx, d.db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSDestroyPrecheck{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no zfs pool record: the pool ledger leg is absent (re-observe before destroying)", spaceUID),
				"uid", spaceUID)
		}
		return ZFSDestroyPrecheck{}, err
	}
	// 台账自洽:绑定的 FsUUID 与记录的 PoolGUID 是同一收据的两个落点
	// (创建链同一事务写入);不一致 = 台账内部冲突,typed INTERNAL。
	if record.PoolGUID != binding.FsUUID {
		return ZFSDestroyPrecheck{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("space %s ledger conflict: binding fs uuid %q != pool record guid %q", spaceUID, binding.FsUUID, record.PoolGUID),
			"uid", spaceUID, "fsUuid", binding.FsUUID, "poolGuid", record.PoolGUID)
	}
	// 身份重验:名字背后的池必须就是台账 GUID 的那个(名字同≠身份同;
	// Provider 读失败/观测到缺席都逐字上抛——fail-closed,不猜)。
	guid, err := d.pools.ReadPoolGUID(ctx, record.PoolName)
	if err != nil {
		return ZFSDestroyPrecheck{}, fmt.Errorf("storage: zfs destroy precheck: pool identity read: %w", err)
	}
	if guid != record.PoolGUID {
		return ZFSDestroyPrecheck{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("pool %q carries GUID %s, not the ledger %s: a name match is never an identity", record.PoolName, guid, record.PoolGUID),
			"reason", ReasonGateIdentityFieldsChanged, "pool", record.PoolName,
			"expected", record.PoolGUID, "observed", guid)
	}
	// 成员作用域:池自身成员表的稳定引用 → rdev 解析 → 扫描行对齐。
	// 行必须自带 zfs_member 签名(devicecandidate.go 同一事实面:标签
	// 坐在 -part1 分区上)——这是擦除 helper 写前匹配腿的证据。
	scan, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return ZFSDestroyPrecheck{}, err
	}
	refs, err := d.pools.PoolMemberPaths(ctx, record.PoolName)
	if err != nil {
		return ZFSDestroyPrecheck{}, fmt.Errorf("storage: zfs destroy precheck: member scope: %w", err)
	}
	rows := scanDeviceRows(scan)
	byMajorMinor := make(map[string]ObservedDevice, len(rows))
	for _, row := range rows {
		byMajorMinor[row.MajorMinor] = row
	}
	judgedByMajorMinor := make(map[string]DeviceJudgement, len(scan.Judged))
	for _, j := range scan.Judged {
		judgedByMajorMinor[j.Device.MajorMinor] = j.Judgement
	}
	members := make([]ObservedDevice, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		majorMinor, err := d.refs.ResolveDeviceRef(ctx, ref)
		if err != nil {
			return ZFSDestroyPrecheck{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"zfs destroy precheck: member ref %s does not resolve to a boot-time major:minor: %v", ref, err)
		}
		if seen[majorMinor] {
			continue
		}
		row, ok := byMajorMinor[majorMinor]
		if !ok || row.Fstype != ZFSMemberFSType {
			return ZFSDestroyPrecheck{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"zfs destroy precheck: member ref %s (%s) does not align to an observed zfs_member row; refusing to guess the erasure scope", ref, majorMinor)
		}
		seen[majorMinor] = true
		members = append(members, row)
	}
	if len(members) == 0 {
		return ZFSDestroyPrecheck{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"zfs destroy precheck resolved no member rows for pool %q; refusing to destroy an unscoped pool", record.PoolName)
	}
	// 系统盘闭包拒绝:成员分区的顶层盘若是 SYSTEM 判定(候选判定的
	// 建立面——root/boot/swap/控制面闭包),擦除绝不落上去。这是块设备
	// 链四拒腿里 SYSTEM_DEVICE_PROTECTED 的 zfs 半边(CheckDestructive-
	// TargetVerdict 的 UUID 匹配腿对 zfs 不可用,词形等价未钉死,见文件头)。
	for _, member := range members {
		disk := topLevelAncestor(scan, member)
		if judgedByMajorMinor[disk.MajorMinor] == DeviceSystem {
			return ZFSDestroyPrecheck{}, errs.E(CodeSystemDeviceProtected,
				fmt.Sprintf("zfs pool %s member %s sits on system device %s (%s): erasure refused",
					record.PoolName, member.MajorMinor, disk.Name, disk.MajorMinor),
				"device", disk.MajorMinor)
		}
	}
	// 外域引用显式问询(看不见的域不等于不存在)。
	foreign, err := d.foreign.ReferencesOnSpace(ctx, spaceUID)
	if err != nil {
		return ZFSDestroyPrecheck{}, fmt.Errorf("storage: foreign references for %s: %w", spaceUID, err)
	}
	if len(foreign) > 0 {
		return ZFSDestroyPrecheck{}, errs.E(CodeDeviceReferenced,
			fmt.Sprintf("space %s is still referenced by foreign domains; the destructive scope cannot be proven", spaceUID),
			"reason", ReasonGateForeignReferences, "referenceHits", compactHits(foreign))
	}
	// NAS 侧引用腿(naslo-j5r3;块设备链 CheckDestructiveTargetVerdict→
	// CollectReferenceHits 的 zfs 半边,结构性对齐架构 §5.1):装载台账
	// 引用事实(绑定/活跃挂载/导入记录/在途迁移,豁免本空间自己的行;
	// 挂载引用经解析端口三态分类——悬空不计,不可读 fail closed 计入),
	// 对成员集逐行跑引用匹配(闭包键 = 全部成员分区键;闭包 UUID = 成员
	// 行携带的池 GUID 词形——另一空间绑定踩同一 GUID 即命中)。refs 端口
	// (StableDeviceRefResolver)与 DeviceRefResolver 同一方法形,直接作
	// 挂载引用解析器。命中 = typed DEVICE_REFERENCED,零池动词零擦除;
	// 装载失败 = 引用事实不完整,fail closed 上抛(不当作「没有引用」)。
	nasRefs, err := loadDeviceReferences(ctx, d.db, d.refs, spaceUID)
	if err != nil {
		return ZFSDestroyPrecheck{}, err
	}
	memberKeys := make([]string, 0, len(members))
	memberUUIDs := make([]string, 0, len(members))
	seenUUID := map[string]bool{}
	for _, member := range members {
		memberKeys = append(memberKeys, member.MajorMinor)
		if member.UUID != "" && !seenUUID[member.UUID] {
			seenUUID[member.UUID] = true
			memberUUIDs = append(memberUUIDs, member.UUID)
		}
	}
	var nasHits []ReferenceHit
	for _, member := range members {
		nasHits = append(nasHits, CollectReferenceHits(member, memberKeys, memberUUIDs, nasRefs)...)
	}
	if len(nasHits) > 0 {
		return ZFSDestroyPrecheck{}, errs.E(CodeDeviceReferenced,
			fmt.Sprintf("zfs pool %s members still carry %d NAS-side reference hit(s); the destructive scope cannot be proven",
				record.PoolName, len(nasHits)),
			"reason", ReasonGateReferenced, "referenceHits", compactHits(nasHits))
	}
	return ZFSDestroyPrecheck{
		Space: space, Binding: binding, Record: record,
		GUIDReadback: guid, Members: members, MemberRefs: refs,
	}, nil
}

// Destroy 执行 zfs 销毁链。任何 typed 拒绝发生在效应之前时零效应零台账
// 行;效应已发生而写后必观察不认账时 typed 上抛、台账零行(结果不明,
// 绝不结算);台账结算段失败时物理销毁已落地,错误逐字上抛(恢复路径:
// zfs 记录行仍在,重试的预检按池缺席 typed 拒绝——显式观察后经停止
// 管理路径收口,绝不盲重试)。
func (d *ZFSSpaceDestroyer) Destroy(ctx context.Context, req ZFSDestroySpaceRequest) (ZFSDestroyOutcome, error) {
	// (0) 词形:全部在效应之前拒绝。
	if strings.TrimSpace(req.SpaceUID) == "" {
		return ZFSDestroyOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"zfs destroy requires the space identity", "field", "spaceUID")
	}
	if req.Anchor == "" {
		return ZFSDestroyOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"zfs destroy requires the previewed anchor as the decision anchor", "field", "anchor")
	}
	// (1) 确认门(428,零效应)。
	if !req.Confirm {
		return ZFSDestroyOutcome{}, errs.E(errs.CodePreconditionRequired,
			"zfs destroy clears the pool and every member signature and requires explicit confirmation",
			"action", "destroy", "confirm", "required")
	}
	// (1.5) 在途尝试分流(naslo-poz7;块设备链同构):RUNNING 尝试行 =
	//       上次链起跑时效应前落行的持久授权。zfs 预检要求池在场可重验
	//       GUID——池已销毁的部分销毁态在预检面恒 typed 拒绝,续作按行内
	//       身份钉走『池 GUID 缺席 + 成员签名』裁决(resumeDestroy),钉
	//       不匹配 typed 拒绝,无盲重试。
	if attempt, found, err := openDestroyAttempt(ctx, d.db, req.SpaceUID); err != nil {
		return ZFSDestroyOutcome{}, err
	} else if found {
		return d.resumeDestroy(ctx, req, attempt)
	}
	// (2) 预检。
	pre, err := d.precheck(ctx, req.SpaceUID)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	// (2.5) 串行闸:成员分区键 try 占用,与 create 族/块设备销毁同一张闸。
	memberKeys := make([]string, 0, len(pre.Members))
	for _, member := range pre.Members {
		memberKeys = append(memberKeys, member.MajorMinor)
	}
	releaseGate, err := d.gate.Acquire(memberKeys)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	defer releaseGate()
	// (3) 决策锚复核。
	if got := zfsDestroyAnchor(req.SpaceUID, pre); got != req.Anchor {
		return ZFSDestroyOutcome{}, errs.E(errs.CodeVersionConflict,
			"the zfs destroy target changed since the preview was approved; re-preview required",
			"spaceUID", req.SpaceUID, "pool", pre.Record.PoolName)
	}
	// (3.5) 效应前落行(naslo-poz7):持久授权(锚)+ 绑定身份钉(池
	//       GUID 词形——预检已证 binding.FsUUID==record.PoolGUID,与
	//       j5r3 引用腿闭包的成员签名同一词源)+ 成员身份钉。一切效应
	//       (zpool destroy 起)之前写入;此后任何失败/崩溃留下 RUNNING
	//       行 = 下次 Destroy 的重入面。拒绝腿(0-3)全部在本行之前,
	//       零行零写。
	attemptID, err := insertDestroyAttemptRow(ctx, d.db, req.SpaceUID, req.Anchor,
		pre.Binding.FsUUID, pre.Binding.Provider, pre.Members)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	// (4) 池销毁效应(恰好一次;busy 数据集的内核拒绝 typed 透传,零台账)。
	receipt, err := d.pools.DestroyPool(ctx, ZFSPoolDestroyEffect{
		PoolName: pre.Record.PoolName, ConfirmGUID: pre.Record.PoolGUID,
	})
	if err != nil {
		return ZFSDestroyOutcome{}, fmt.Errorf("storage: zfs destroy pool %s: %w", pre.Record.PoolName, err)
	}
	if receipt.DestroyedGUID != pre.Record.PoolGUID {
		return ZFSDestroyOutcome{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("zfs destroy receipt reports guid %s, not the confirmed %s; refusing to settle a mismatched receipt", receipt.DestroyedGUID, pre.Record.PoolGUID),
			"pool", pre.Record.PoolName, "expected", pre.Record.PoolGUID, "observed", receipt.DestroyedGUID)
	}
	// (5) 成员擦除效应(逐成员分区;证据 = 预检观察到的 zfs_member 行
	//     UUID,helper 写前匹配腿对着它核验)。INVOCATION_UNCERTAIN 走
	//     有界确定性重试窗(wipeMember,naslo-htp6):先观察证明残留
	//     再显式重擦——zpool destroy 撕毁池后内核对成员分区的持有可能
	//     晚于 helper 的 wipefs(run22 腿9:第二成员 POST_WIPE_UNPROVEN),
	//     残留是世界仍携带目标的证明,重擦有据(非盲重试,纪律 6);
	//     观察证明签名缺席则按缺席事实收口(纪律 4:先观察)。
	receipts := make([]DestroyReceipt, 0, len(pre.Members))
	wiped := make([]string, 0, len(pre.Members))
	for _, member := range pre.Members {
		receipt, err := d.wipeMember(ctx, member)
		if err != nil {
			return ZFSDestroyOutcome{}, err
		}
		// 逐成员认账(naslo-poz7):收据核验后即时追加 wiped_json
		// (CAS on RUNNING)——后续成员失败时已清进度持久在场。
		wiped = append(wiped, member.MajorMinor)
		if err := recordDestroyMemberWiped(ctx, d.db, attemptID, wiped); err != nil {
			return ZFSDestroyOutcome{}, err
		}
		receipts = append(receipts, receipt)
	}
	// (6) 写后必观察:水位线 + 新鲜观察 + 每成员分区签名缺席(有界
	// 传播窗重试,效应从不重试——confirmPostEffectScan 同款)。
	watermark := d.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return ZFSDestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-destroy observation was not collected after the effects (waterline %s); the pre-effect world cannot confirm the member signature absence",
			watermark.Format(time.RFC3339))
	}
	allMembersBlank := func(s *CommittedScan) bool {
		for _, member := range pre.Members {
			row, found := findDeviceRow(s, member.MajorMinor)
			if !found || row.UUID != "" || row.Fstype != "" {
				return false
			}
		}
		return true
	}
	scan2, confirmed, err := confirmPostEffectScan(ctx, d.scans, d.stale, scan2, allMembersBlank)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	if !confirmed {
		return ZFSDestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-destroy observation does not confirm the signature absence on every pool member (%d member(s) of pool %s); refusing to settle an uncertain effect",
			len(pre.Members), pre.Record.PoolName)
	}
	device2, _ := findDeviceRow(scan2, pre.Members[0].MajorMinor)
	// (7) 台账收口:同一事务 Managed→External + 绑定行删除 + zfs 记录行
	// 退役 + 尝试行 SETTLED(naslo-poz7:授权与结算原子,行已非 RUNNING
	// = typed 冲突回滚)+ storage.destroy 审计行(池 GUID 与成员集进
	// details)。
	if err := ReleaseSpace(ctx, d.db, req.SpaceUID, pre.Space.EntityVersion,
		WithSpaceAudit(SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"backend":   BackendZFS,
				"pool":      pre.Record.PoolName,
				"pool_guid": pre.Record.PoolGUID,
				"members":   strings.Join(memberKeys, ","),
				"attempt":   attemptID,
			},
		}),
		WithZFSRecordRemoval(pre.Record.UID),
		WithDestroyAttemptSettlement(attemptID)); err != nil {
		return ZFSDestroyOutcome{}, err
	}
	// (8) 重读落账后的空间行。
	final, err := GetSpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	return ZFSDestroyOutcome{
		Space:          final,
		DestroyedGUID:  receipt.DestroyedGUID,
		ClearedFSUUID:  pre.Record.PoolGUID,
		Device:         device2,
		Receipt:        receipts[0],
		MemberReceipts: receipts,
	}, nil
}

// resumeDestroy 是 RUNNING 尝试行的续作腿(naslo-poz7;Destroy 的 (1.5)
// 分流入口,块设备链同构但身份面换轨)。zfs 预检要求池在场可重验 GUID
// ——池已 zpool destroy 的部分销毁态在预检面恒 typed 拒绝;续作的授权
// 与成员身份来自尝试行的持久钉。任何 typed 拒绝 = 行保持 RUNNING + 零
// 台账写(无盲重试)。
//
//	(R1) 台账身份钉:空间在且 Managed;绑定在、Provider=zfs、FsUUID==
//	     行钉(池 GUID 词形);zfs 记录行在且 PoolGUID==行钉(结算事务
//	     退役它,缺席 = 授权越过了台账);请求锚==行锚(失配 409)。
//	(R2) 串行闸:行钉成员分区键 try 占用(与正常链同一张装配闸)。
//	(R3) 池裁决(票面身份面:池 GUID 缺席 + 成员签名,不搬用块设备腿):
//	     按记录池名读 GUID——只把词形证实的缺席(typed OBSERVATION_STALE,
//	     Provider 面 naslo-b4p6d 的 no-such-pool 词形分诊)读作池效应已
//	     落地,不重发;读到==钉 = 池仍活着,身份绑定重发 DestroyPool 恰
//	     一次(ConfirmGUID=钉,Provider 面自带重核);读到≠钉 = typed
//	     DEVICE_IDENTITY_MISMATCH;transport 错误 / 非缺席的读失败(权限
//	     类/池损坏/未知诊断)= fail-closed 逐字上抛,绝不当作「池已销毁」
//	     ——未 destroy 的在役池不得进入成员擦除。
//	(R4) 新鲜观察 + 逐成员裁决(进度是缓存,观察是事实;块设备腿同款
//	     分流,zfs 词形):认账跳过/缺席 NOT_FOUND·DEVICE_ABSENT/身份
//	     钉失配/空白观察补认(零效应)/仍带池签名(UUID==钉)续跑擦除
//	     (wipeMember,htp6 有界确定性重试窗续用)/外来签名 typed 拒。
//	(R5) 写后必观察:全体钉成员空白(水位线+有界传播窗,正常链同款)。
//	(R6) 结算:ReleaseSpace(审计 + zfs 记录行退役 + 尝试行 SettleCAS
//	     同事务——与空间 External/绑定删除原子)。
//	(R7) 重读空间行。
func (d *ZFSSpaceDestroyer) resumeDestroy(ctx context.Context, req ZFSDestroySpaceRequest, attempt destroyAttempt) (ZFSDestroyOutcome, error) {
	// (R1) 台账身份钉:持久授权对当前台账的回查。
	space, err := GetSpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	if space.Management != ManagementManaged {
		return ZFSDestroyOutcome{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: resuming a zfs destroy requires a managed space", req.SpaceUID, space.Management),
			"uid", req.SpaceUID, "management", space.Management)
	}
	binding, err := GetBinding(ctx, d.db, req.SpaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSDestroyOutcome{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no backend binding: the open destroy attempt outlived its ledger", req.SpaceUID),
				"uid", req.SpaceUID)
		}
		return ZFSDestroyOutcome{}, err
	}
	if binding.Provider != BackendZFS || binding.FsUUID != attempt.FsUUID {
		return ZFSDestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("zfs destroy resume: space %s is bound to %s fs uuid %s, not the attempt pin %s; the durable authorization does not cover this binding",
				req.SpaceUID, binding.Provider, binding.FsUUID, attempt.FsUUID),
			"reason", ReasonGateIdentityFieldsChanged, "expected", attempt.FsUUID, "observed", binding.FsUUID)
	}
	record, err := getZFSRecordBySpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return ZFSDestroyOutcome{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no zfs pool record: the open destroy attempt outlived its ledger", req.SpaceUID),
				"uid", req.SpaceUID)
		}
		return ZFSDestroyOutcome{}, err
	}
	if record.PoolGUID != attempt.FsUUID {
		return ZFSDestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("zfs destroy resume: pool record of %s carries guid %s, not the attempt pin %s", req.SpaceUID, record.PoolGUID, attempt.FsUUID),
			"reason", ReasonGateIdentityFieldsChanged, "expected", attempt.FsUUID, "observed", record.PoolGUID)
	}
	if req.Anchor != attempt.Anchor {
		return ZFSDestroyOutcome{}, errs.E(errs.CodeVersionConflict,
			"the resume anchor does not match the durable authorization of the open zfs destroy attempt; the approved world and this continuation differ",
			"spaceUID", req.SpaceUID, "attempt", attempt.UID)
	}
	// (R2) 串行闸(正常链同款:键在整段续作期间持有,链出口释放)。
	memberKeys := make([]string, 0, len(attempt.Members))
	for _, pin := range attempt.Members {
		memberKeys = append(memberKeys, pin.MajorMinor)
	}
	releaseGate, err := d.gate.Acquire(memberKeys)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	defer releaseGate()
	// (R3) 池裁决:按记录池名读 GUID,缺席/在场换轨。
	destroyedGUID := attempt.FsUUID
	guid, gerr := d.pools.ReadPoolGUID(ctx, record.PoolName)
	switch {
	case gerr == nil && guid == attempt.FsUUID:
		// 池仍活着:身份绑定重发恰一次(崩溃窗在 zpool destroy 之前)。
		receipt, derr := d.pools.DestroyPool(ctx, ZFSPoolDestroyEffect{
			PoolName: record.PoolName, ConfirmGUID: attempt.FsUUID,
		})
		if derr != nil {
			return ZFSDestroyOutcome{}, fmt.Errorf("storage: zfs destroy resume %s: pool destroy: %w", attempt.UID, derr)
		}
		if receipt.DestroyedGUID != attempt.FsUUID {
			return ZFSDestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("zfs destroy resume: destroy of %q reported guid %s, not the pinned %s", record.PoolName, receipt.DestroyedGUID, attempt.FsUUID),
				"reason", ReasonGateIdentityFieldsChanged, "pool", record.PoolName,
				"expected", attempt.FsUUID, "observed", receipt.DestroyedGUID)
		}
	case gerr == nil:
		return ZFSDestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("zfs destroy resume: pool %q carries GUID %s, not the pinned %s: a name match is never an identity",
				record.PoolName, guid, attempt.FsUUID),
			"reason", ReasonGateIdentityFieldsChanged, "pool", record.PoolName,
			"expected", attempt.FsUUID, "observed", guid)
	case errs.Is(gerr, errs.CodeObservationStale):
		// 词形证实的缺席:池效应已落地(Provider 面的 no-such-pool 词形
		// 分诊, naslo-b4p6d)——不重发 zpool destroy。非缺席的读失败在
		// Provider 面已是 typed DEPENDENCY_BLOCKED,落到 default 臂。
	default:
		// transport 错误 / 非缺席的读失败:证明不了在场也证明不了缺席,
		// fail-closed(未 destroy 的在役池绝不进入成员擦除)。
		return ZFSDestroyOutcome{}, fmt.Errorf("storage: zfs destroy resume %s: pool identity read: %w", attempt.UID, gerr)
	}
	// (R4) 新鲜观察 + 逐成员裁决。
	scan, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return ZFSDestroyOutcome{}, err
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
			return ZFSDestroyOutcome{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
				"zfs destroy resume: member %s of the durable attempt is absent from complete observation; the erasure scope cannot be proven",
				pin.MajorMinor)
		}
		if !memberPinMatches(pin, row) {
			return ZFSDestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("zfs destroy resume: member %s answers serial=%q size=%d, not the attempt pin (serial=%q size=%d); the disk behind the erasure scope changed",
					pin.MajorMinor, row.Serial, row.SizeBytes, pin.Serial, pin.SizeBytes),
				"reason", ReasonGateIdentityFieldsChanged, "device", pin.MajorMinor)
		}
		switch {
		case row.UUID == "" && row.Fstype == "":
			// 观察补认:效应收据在崩溃窗丢失时,空白世界是权威(零效应)。
		case row.UUID == attempt.FsUUID:
			// 续跑擦除:htp6 有界确定性重试窗续用(UNCERTAIN 先观察,
			// 残留重擦有据)。
			receipt, werr := d.wipeMember(ctx, row)
			if werr != nil {
				return ZFSDestroyOutcome{}, werr
			}
			receipts = append(receipts, receipt)
		default:
			return ZFSDestroyOutcome{}, errs.E(CodeDeviceIdentityMismatch,
				fmt.Sprintf("zfs destroy resume: member %s carries pool signature %q, not the pinned %q; the authorized target changed under the attempt",
					pin.MajorMinor, row.UUID, attempt.FsUUID),
				"reason", ReasonGateIdentityFieldsChanged, "device", pin.MajorMinor)
		}
		wiped = append(wiped, pin.MajorMinor)
		if err := recordDestroyMemberWiped(ctx, d.db, attempt.UID, wiped); err != nil {
			return ZFSDestroyOutcome{}, err
		}
	}
	// (R5) 写后必观察(正常链同款:水位线兜底 + 有界传播窗重观察)。
	watermark := d.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, d.scans)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return ZFSDestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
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
		return ZFSDestroyOutcome{}, err
	}
	if !confirmed {
		return ZFSDestroyOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-resume observation does not confirm the signature absence on every member of the durable attempt (%d member(s) of pool guid %s); refusing to settle an uncertain effect",
			len(attempt.Members), attempt.FsUUID)
	}
	device2, _ := findDeviceRow(scan2, attempt.Members[0].MajorMinor)
	// (R6) 结算:zfs 记录行退役 + 尝试行 SETTLED 与 ReleaseSpace 同事务。
	if err := ReleaseSpace(ctx, d.db, req.SpaceUID, space.EntityVersion,
		WithSpaceAudit(SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"backend":   BackendZFS,
				"pool":      record.PoolName,
				"pool_guid": attempt.FsUUID,
				"members":   strings.Join(memberKeys, ","),
				"attempt":   attempt.UID,
				"resumed":   "true",
			},
		}),
		WithZFSRecordRemoval(record.UID),
		WithDestroyAttemptSettlement(attempt.UID)); err != nil {
		return ZFSDestroyOutcome{}, err
	}
	// (R7) 重读落账后的空间行(写后必观察:outcome 携带台账事实)。
	final, err := GetSpace(ctx, d.db, req.SpaceUID)
	if err != nil {
		return ZFSDestroyOutcome{}, err
	}
	// 零新效应的续作没有新收据可携带:主收据按 (R5) 的观察事实合成
	// (全体成员空白已确认——观察即证明;DeviceRef 与链内引用词形同源)。
	receipt := DestroyReceipt{DeviceRef: "/dev/block/" + attempt.Members[0].MajorMinor, Cleared: true}
	if len(receipts) > 0 {
		receipt = receipts[0]
	}
	return ZFSDestroyOutcome{
		Space:          final,
		DestroyedGUID:  destroyedGUID,
		ClearedFSUUID:  attempt.FsUUID,
		Device:         device2,
		Receipt:        receipt,
		MemberReceipts: receipts,
	}, nil
}

// zfsMemberWipeAttempts 是成员擦除效应的尝试上限(初次 + 有界确定性
// 重擦,naslo-htp6)。zpool destroy 撕毁池之后,内核对成员分区的持有
// (设备开启引用回收/uevent 传播)可能晚于 helper 的 wipefs 落地——
// helper 的效应后 blkid 探针因此不认账(POST_WIPE_UNPROVEN,VM run22
// 腿9 逐字:第二成员擦除后 zfs_member 签名仍在,日志 agg-privileged-
// vertical-20261021-132311.log)。窗口内每次推进都是「观察证明签名仍在
// → 显式重擦」的确定性重试(世界仍携带目标,重擦不是覆盖未知结果,
// 纪律 6);观察证明签名缺席时按缺席事实收口(纪律 4:结果不明先
// 观察,绝不盲重试);窗口耗尽仍残留 = typed UNCERTAIN 诚实上抛,
// 台账零结算。
const zfsMemberWipeAttempts = 2

// wipeMember 执行单个成员分区的擦除效应并处理 UNCERTAIN 窗:
//   - 答复确定(成功收据 / 非 UNCERTAIN 的 typed 拒绝)→ 原样结算/
//     逐字上抛,不重试;
//   - INVOCATION_UNCERTAIN → 先观察(效应已尝试即宣告世界可能变更,
//     ScanInvalidator.ForceRefresh + 新鲜观察,naslo-26k/10 同规):
//     成员行签名已缺席 = 效应由域级观察收口,按缺席事实合成收据
//     (DeviceRef 渲染与链内引用词形同源 /dev/block/<major:minor>);
//     签名仍在(或行缺席 = 连缺席都证明不了)= 残留,attempt 未耗尽
//     时显式重擦,耗尽后 helper 的 UNCERTAIN 逐字上抛。
func (d *ZFSSpaceDestroyer) wipeMember(ctx context.Context, member ObservedDevice) (DestroyReceipt, error) {
	var lastErr error
	for attempt := 1; attempt <= zfsMemberWipeAttempts; attempt++ {
		receipt, err := d.wipe.WipeDevice(ctx, DestroyRequest{
			MajorMinor: member.MajorMinor,
			Serial:     member.Serial,
			SizeBytes:  member.SizeBytes,
			FSUUID:     member.UUID,
		})
		if err == nil {
			if !receipt.Cleared {
				return DestroyReceipt{}, errs.E(errs.CodeInternal,
					"zfs destroy wipe did not report the signature-absence confirmation; refusing to settle on an unobserved receipt",
					"device", member.MajorMinor)
			}
			return receipt, nil
		}
		if !errs.Is(err, errs.CodeOperationUncertain) {
			// 确定性失败/typed 拒绝:逐字上抛,不重试(纪律 6)。
			return DestroyReceipt{}, fmt.Errorf("storage: zfs destroy: wipe member %s: %w", member.MajorMinor, err)
		}
		lastErr = err
		// UNCERTAIN:先观察再裁决。效应已尝试,既有观察全部退休。
		d.stale.ForceRefresh()
		scan, oerr := requireFreshScan(ctx, d.scans)
		if oerr != nil {
			return DestroyReceipt{}, oerr
		}
		row, found := findDeviceRow(scan, member.MajorMinor)
		if found && row.UUID == "" && row.Fstype == "" {
			return DestroyReceipt{DeviceRef: "/dev/block/" + member.MajorMinor, Cleared: true}, nil
		}
		// 残留:attempt 未耗尽 → 显式重擦(世界仍携带目标,重擦有据)。
	}
	return DestroyReceipt{}, fmt.Errorf(
		"storage: zfs destroy: wipe member %s: %w", member.MajorMinor, lastErr)
}

// zfsDestroyAnchor 是决策锚:对「空间版本 + 绑定身份 + 记录身份 + 池
// GUID 读回 + 成员集」的规范序摘要(destroyAnchor 同法系)。
func zfsDestroyAnchor(spaceUID string, pre ZFSDestroyPrecheck) string {
	members := make([]string, 0, len(pre.Members))
	for _, m := range pre.Members {
		members = append(members, m.MajorMinor)
	}
	sort.Strings(members)
	h := sha256.New()
	fmt.Fprintf(h,
		"naslo-zfs-destroy-anchor-v1\x00space=%s\x00version=%d\x00binding=%s\x00fsuuid=%s\x00record=%s\x00pool=%s\x00guid=%s\x00guidreadback=%s\x00members=%s",
		spaceUID, pre.Space.EntityVersion, pre.Binding.UID, pre.Binding.FsUUID,
		pre.Record.UID, pre.Record.PoolName, pre.Record.PoolGUID, pre.GUIDReadback,
		strings.Join(members, ","))
	return hex.EncodeToString(h.Sum(nil))
}

// getZFSRecordBySpace 按空间身份读 zfs 记录行(UNIQUE(space_uid) 单行;
// 缺席 = typed NOT_FOUND)。
func getZFSRecordBySpace(ctx context.Context, db ControlDB, spaceUID string) (ZFSRecord, error) {
	var out ZFSRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetZFSRecordBySpaceUID(ctx, spaceUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "zfs record not found")
		}
		if err != nil {
			return fmt.Errorf("storage: get zfs record by space: %w", err)
		}
		out, err = zfsRecordFromValues(row.Uid, row.SpaceUid, row.PoolName, row.PoolGuid,
			row.Dataset, row.MountPoint, row.State, row.CreatedAt, row.UpdatedAt)
		return err
	})
	return out, err
}
