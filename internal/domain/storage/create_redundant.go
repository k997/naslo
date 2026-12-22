package storage

// 冗余空间创建的执行面(naslo-d3z.3,architecture.md §5.1「mdadm/LVM:
// 保持其真实设备/卷关系;由局部存储后端代码提供创建、扩容和维护;
// Btrfs/ZFS:使用原生结构及身份」)。链路与 create_disk.go 同一法系:
//
//	请求词形 → 新鲜观察 → 逐成员四拒腿闸(全部放行才有效应)→
//	聚合效应(恰好一次)→ 收据核算 → [块设备后端:上层格式化效应] →
//	写后必观察 → 空间+绑定 → 挂载意图→fstab 结算。
//
// 与单盘链的差异(后端语义,不强行统一,§5.1):
//   - 效应是多盘聚合:收据必须自带新后端对象的自观察身份(mdadm ARRAY
//     UUID / LVM vg:lv UUID / Btrfs FS UUID)且逐成员读回——少一个成员
//     都拒绝落账(成员盘身份钉扎的效应侧半);
//   - mdadm/LVM 聚合出的是块设备:其上再经既有 FormatEffect 格式化,
//     写后观察认上层文件系统身份(与单盘同一收据纪律);
//   - Btrfs 的 mkfs 就是格式化:无第二效应,写后观察按"每个成员都携带
//     btrfs 签名+FS UUID"裁决(2026-10-06 宿主实测:多设备 Btrfs 的
//     lsblk 冻结向量在每个成员上都报 fstype=btrfs+uuid);
//   - mergerfs 聚合腿(naslo-bene;词形实机钉:2026-10-16 VM 竖切
//     mergerfs-vertical 4/4 PASS,fsname= 与 fstab 词形见其腿4,日志
//     tests/vm/build/mergerfs-vertical-20261016-202554.log):它聚合既有
//     目录、零格式化——成员是目录分支不是盘(不进四拒腿闸,进独立的
//     「已存在目录」写前观察腿),效应是挂载(helper 特权通道,词形
//     `-o allow_other,default_permissions,fsname=<身份>`,fstab 词形
//     `<分支表> <挂载点> fuse.mergerfs allow_other,default_permissions,
//     fsname=<身份> 0 0` 实机装载验证),身份是产品铸造的 fsname
//     (挂载表 source 随之换写 = nasd 非 root 可读的身份读回面);挂载
//     持久化走既有 fstab 链(SettleMount 探针的 fuse.mergerfs 腿)。
//   - ZFS 池腿(naslo-bene 放行;词形实机钉:2026-10-16 VM 竖切
//     zfs-vertical 9/9 PASS 48 断言,日志 tests/vm/build/zfs-vertical-
//     20261016-202753.log):§5.1「ZFS:使用原生结构及身份」。成员是
//     盘(与块设备链同一张四拒腿闸),效应 = 建池(旋钮+cachefile+
//     池根 fence)+建数据集(canmount=noauto 模板),收据 = 池 GUID
//     读回;身份持久走 space_bindings(FsUUID=池 GUID,identity_kind=
//     zfs.pool_guid),挂载意图走 storage_zfs_pool_records(zfs 在 fstab
//     词表外且盲挂禁止落盘,fstab 链对它恒拒——挂载持久化是数据集
//     显式动词的意图台账,不是 fstab 影子);结算 = SettleZFSDataset-
//     Mount(数据集显式 mount 效应 + 挂载表 fstype=zfs 观察 + CAS
//     MOUNTED)。装配未接效应面时按 UNSUPPORTED 如实拒绝(终态词保留
//     给真正不支持的装配,不冒充)。
//
// 端口(装配层注入;测试注入替身):FreshScanSource / DeviceRefResolver /
// FormatEffect / MountApplyOptions 与单盘链共用;RedundantCreateEffect 是
// 本面新增的聚合效应端口;ScanInvalidator 是效应后重观察缝(naslo-w10 的
// 缝随链转正同批接上,naslo-0vl——聚合与上层格式化都是破坏性效应,效应后
// 重观察绝不能复用效应前观察)。真实 mdadm/LVM/mkfs.btrfs 动作的命令类、
// 特权与实机钉死归 tests/vm 腿(任务报告附清单)。
//
// 三态与零写纪律:任何闸拒绝/效应失败/收据不认账/重观察不认账 → 台账
// 零行、空间/绑定/挂载记录全无;效应已发生而观察证明不了结果 →
// OBSERVATION_STALE(结果不明,绝不结算成已创建,绝不重试第二效应)。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/ids"
)

// mergerfs 分支链的 typed reason token(Details["reason"],封闭词表)。
const (
	// ReasonMergerfsBranchUnobservable:分支目录观察不出(权限/IO)——
	// 写前观察腿 fail-closed,零效应。
	ReasonMergerfsBranchUnobservable = "MERGERFS_BRANCH_UNOBSERVABLE"
	// ReasonMergerfsBranchNotDirectory:分支存在但不是目录。
	ReasonMergerfsBranchNotDirectory = "MERGERFS_BRANCH_NOT_DIRECTORY"
)

// RedundantMemberSpec 是请求侧的成员盘钉扎:方案时刻的身份期望,执行面
// 逐成员过闸重核(四拒腿,与单盘同一张闸)。
type RedundantMemberSpec struct {
	// MajorMinor 是方案选定的 boot 期内核身份。
	MajorMinor string
	// DeviceRef 是稳定设备引用(/dev/disk/by-id/...;效应按它执行)。
	DeviceRef string
	// 方案时刻的强字段期望(缺则按空串——闸以 maj:min + 空盘假定闭合)。
	ExpectedWWN       string
	ExpectedSerial    string
	ExpectedSizeBytes int64
}

// CreateRedundantSpaceRequest 是冗余空间创建请求。
type CreateRedundantSpaceRequest struct {
	Name string
	// Layout 是方案选定的布局(冻结词表;后端身份由布局派生)。
	Layout string
	// Members 是成员盘(至少布局最小数;mergerfs 不走本执行面)。
	Members []RedundantMemberSpec
	// Branches 是 mergerfs 聚合的既有目录分支(仅 mergerfs 布局;聚合
	// 既有目录、零格式化,§5.1「后端先聚合文件树,再作为空间使用」)。
	// 词形与存在性在域面钉(分支不是盘:不进四拒腿闸,进独立的
	// 「已存在目录」写前观察腿),其余布局提交 Branches 词形级拒绝。
	Branches []string
	// MountPoint 是空间挂载点(绝对路径)。
	MountPoint string
	// FSType 仅块设备后端(mdadm/LVM)必填:聚合设备上的上层文件系统
	// (fstab 封闭词表内)。Btrfs 必须为空——mkfs.btrfs 就是格式化;
	// mergerfs 必须为空——聚合零格式化。词形级拒绝,不静默忽略。
	FSType       string
	MountOptions string
	// Actor 是发起创建的会话主体(naslo-2ea0:聚合效应+格式化腿的审计行
	// 以它记 actor_id;api 面从会话门透传)。
	Actor string
	// AdvancedStorage 授权成员中含高级准入类设备(usb 等非标准 transport;
	// 证据不可分类的设备同路径——2026-10-21 设备分类裁决第5条)。
	// SharedOwnershipConfirmed 确认成员中含共享访问类设备(iscsi/
	// nvme-fabric)的本机使用归属(裁决第8条)。授权绑定本请求的成员集
	// (裁决第10条:逐成员身份漂移由执行闸 409,重新授权)。mergerfs 布局
	// 的成员是目录分支,不消费本授权。
	AdvancedStorage          bool
	SharedOwnershipConfirmed bool
}

// RedundantEffectRequest 是聚合效应端口的输入(闸放行后恰好一次)。
//   - Members 对块设备后端是放行后的成员稳定设备引用(按请求序);对
//     mergerfs 是聚合的既有目录分支(按请求序)——引用语义由布局决定,
//     收据按同一序读回。
//   - Options 是后端封闭词表参数(chunk 大小等)。本构建强制为空:参数
//     词表未在实机钉死,不得凭想象放行(纪律 9);VM 腿钉死后随词表放行。
//   - MountPoint/FSName 仅 mergerfs 腿消费:挂载目标与产品铸造的聚合
//     身份(fsname;挂载表 source 与 fstab 选项共用同一词)。PoolName
//     仅 zfs 腿消费:产品铸造的池名。块设备后端对各者零消费,收据核算
//     不携带。
type RedundantEffectRequest struct {
	// Layout 是冻结词表布局词。
	Layout string
	// Members 是放行后的成员引用(设备引用或目录分支,语义随布局)。
	Members []string
	Options []string
	// MountPoint 是 mergerfs 聚合/zfs 数据集的挂载目标(绝对路径;域面
	// 挂载根钉扎之后的有效值)。
	MountPoint string
	// FSName 是 mergerfs 聚合的产品身份(域面铸造,provider 词形闸复核;
	// 挂载 -o fsname= 与 fstab 选项同词)。
	FSName string
	// PoolName 是 zfs 池的产品铸造寻址词(域面铸造;名字不是身份,池
	// GUID 才是——收据核算按 GUID 认账)。
	PoolName string
}

// RedundantCreateReceipt 是聚合效应的收据:效应对自己结果的观察(写后必
// 观察的效应侧半)。BackendIdentity 为空 = 效应没有自证,执行面拒绝落账。
type RedundantCreateReceipt struct {
	Backend string
	Layout  string
	// BackendIdentity 是新后端对象的自观察身份:mdadm=ARRAY UUID(冒号
	// 十六进制)、lvm=vg_uuid:lv_uuid、btrfs=FS UUID(2026-10-06 实测样本
	// 逐字形态,见 providers 各包 testdata)、zfs=池 GUID 十进制串
	// (zpool get guid,2026-10-16 VM 竖切 leg2 逐字)。
	BackendIdentity string
	// DeviceRef 是聚合产物的稳定引用:mdadm=/dev/mdN 类内核节点(由装配
	// 解析为 by-id/by-uuid 形态)、lvm=/dev/<vg>/<lv>、btrfs=/dev/disk/
	// by-uuid/<fsuuid>(任一成员可挂,内核按 FS UUID 装配全部成员)、
	// zfs=数据集名 <pool>/<leaf>(挂载与读回动词的寻址词)。
	DeviceRef string
	// Members 是读回的实际成员引用(与请求同一引用形态;序=读回序)。
	// 收据必须覆盖请求的全部成员:少一个 = 结果不明,拒绝落账。
	Members []string
}

// RedundantSpaceOutcome 是创建链的产出事实(台账行,非内存投影)。
type RedundantSpaceOutcome struct {
	Space           Space
	Binding         Binding
	Mount           MountRecord
	FstabBackupPath string
	// Receipt 是效应收据(审计证据:后端身份+成员读回)。
	Receipt RedundantCreateReceipt
	// ZFS 是 zfs 池腿的意图记录(MOUNTED 结算行;其余布局 nil——
	// zfs 的挂载持久化不走 mount_records,台账形状见 zfspool.go)。
	ZFS *ZFSRecord
}

// RedundantCreateEffect 是聚合效应端口(特权多盘动作的消费侧窄接口)。
// 实现必须三态诚实:效果已发生而收据证明不了 → typed
// OPERATION_UNCERTAIN,执行面原样上抛、绝不重试第二个效应(纪律 4/6)。
type RedundantCreateEffect interface {
	CreateRedundant(ctx context.Context, req RedundantEffectRequest) (RedundantCreateReceipt, error)
}

// RedundantSpaceCreator 编排冗余空间创建链。块设备后端(mdadm/LVM)的
// 上层格式化复用既有 FormatEffect;btrfs 无第二效应。全部端口构造期
// fail-closed(纪律 7)。
type RedundantSpaceCreator struct {
	db     ControlDB
	scans  FreshScanSource
	effect RedundantCreateEffect
	// format 仅块设备后端需要;构造为 nil 而请求落到块设备后端时运行期
	// typed 拒绝(构造期不强制:纯 btrfs 部署合法)。
	format FormatEffect
	refs   DeviceRefResolver
	// stale 是效应后重观察缝(naslo-0vl):聚合效应/btrfs mkfs/上层格式化
	// 都真实改变成员盘世界,没有它效应后的重观察可能原样复用效应前的
	// COMPLETE(naslo-w10 在单盘链钉死的击穿路径),构造期即拒绝。
	stale ScanInvalidator
	mount MountApplyOptions
	// nested 是纳管前嵌套挂载观察缝(§5.2,naslo-7nt0):注册根之下已有
	// 挂载点 → typed 拒绝,零效应零台账。装配注入 files 域的注册面观察。
	nested NestedMountScanner
	// gate 是按设备键的进程内串行闸(naslo-dvd6):缺省自带私有实例;
	// 装配层经变参注入与单盘链共享的实例时,跨链重叠成员集互斥同归一张闸。
	gate *CreateSerialGate
	// spaceRoot 是创建面的产品挂载根(构造期从 mount 选项解析;词形
	// 拒绝腿据此把请求挂载点钉在根内,naslo-fe1p)。
	spaceRoot string
}

// NewRedundantSpaceCreator 装配创建器;聚合效应端口或重观察缝缺席是部署
// 错误,typed 拒绝。gate 变参(naslo-dvd6)语义与 NewSingleDiskCreator
// 同规:不传 = 自带私有串行闸;显式传入 = 装配共享;显式 nil 是部署错误。
func NewRedundantSpaceCreator(db ControlDB, scans FreshScanSource, effect RedundantCreateEffect,
	format FormatEffect, refs DeviceRefResolver, stale ScanInvalidator, mount MountApplyOptions,
	nested NestedMountScanner, gate ...*CreateSerialGate) (*RedundantSpaceCreator, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: redundant creator requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: redundant creator requires a fresh scan source")
	}
	if effect == nil {
		return nil, errs.E(errs.CodeInternal, "storage: redundant creator requires a redundant create effect")
	}
	if refs == nil {
		return nil, errs.E(errs.CodeInternal, "storage: redundant creator requires a device ref resolver")
	}
	if stale == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: redundant creator requires a scan invalidator; a post-effect re-observation cannot be guaranteed without it")
	}
	if nested == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: redundant creator requires a nested mount scanner; pre-adoption nested-mount identification (§5.2) must be real, not absent")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	spaceRoot, err := spacesMountRoot(mount)
	if err != nil {
		return nil, err
	}
	serial, err := createGateOrOwn("redundant creator", gate)
	if err != nil {
		return nil, err
	}
	return &RedundantSpaceCreator{db: db, scans: scans, effect: effect, format: format,
		refs: refs, stale: stale, mount: mount, nested: nested, gate: serial, spaceRoot: spaceRoot}, nil
}

// SerialGate 暴露本创建器持有的串行闸(装配观测缝,与单盘链同款)。
func (c *RedundantSpaceCreator) SerialGate() *CreateSerialGate { return c.gate }

// Create 执行冗余空间创建链。任何拒绝零写;逐成员闸全部放行之前效应零调用。
func (c *RedundantSpaceCreator) Create(ctx context.Context, req CreateRedundantSpaceRequest) (RedundantSpaceOutcome, error) {
	// (0) 请求词形:全部在效应之前拒绝。
	backend, err := validateRedundantRequest(req)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 挂载点钉在产品空间挂载根内(naslo-fe1p):前端由名字派生
	// /srv/spaces/<name>,域面同构 fail-closed——API 直调提交的穿越
	// 挂载点在任何观察消费/效应之前 typed 拒。
	mountPoint, err := normalizeSpaceMountPath(req.MountPoint, c.spaceRoot)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	if backend == BackendMergerfs {
		// mergerfs 聚合腿(naslo-bene):分支既有目录 → 挂载效应(helper
		// 特权通道,词形 VM 实机钉死)→ fstab 持久化(既有 fstab 链,
		// 探针带 fuse.mergerfs 腿)。装配未接效应面时按 UNSUPPORTED 如实
		// 拒绝(终态词保留给真正不支持的装配,不冒充)。
		return c.createMergerfs(ctx, req, mountPoint)
	}
	if backend == BackendZFS {
		// ZFS 池腿(naslo-bene 放行):成员盘四拒腿闸 → 池+数据集效应
		// (Provider 原生动词,词形 VM 实机钉死)→ 身份/挂载意图持久
		// (storage_zfs_pool_records,非 fstab 面)→ 数据集显式挂载结算
		// (SettleZFSDatasetMount)。装配未接效应面时按 UNSUPPORTED 如实
		// 拒绝(同上,终态词不冒充)。
		return c.createZFS(ctx, req, mountPoint)
	}
	blockBackend := backend == BackendMDADM || backend == BackendLVM
	if blockBackend {
		if c.format == nil {
			return RedundantSpaceOutcome{}, errs.E(errs.CodeInternal,
				"storage: block-device redundant layout requires a format effect on the assembled device",
				"backend", backend)
		}
		if !helper.FstabFSTypeAllowed(req.FSType) || helper.BlindMountForbidden(req.FSType) {
			return RedundantSpaceOutcome{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("redundant block-device creation does not offer fsType %q (outside the fstab closed vocabulary, or blind-mount forbidden)", req.FSType),
				"field", "fsType", "fsType", req.FSType)
		}
	}
	if _, err := normalizeMountOptions(req.MountOptions); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	if len(req.Members) == 0 {
		return RedundantSpaceOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"redundant creation requires member disks", "field", "members")
	}
	if err := ValidateRedundantLayout(req.Layout, backend, len(req.Members)); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	deviceRefs, majorMinors, err := normalizeRedundantMemberIdentities(req.Members)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// (1) 串行闸(naslo-dvd6):全体成员设备键的进程内 try 占用——词形
	//     校验之后、任何观察消费之前。键粒度=major:minor 集合有交集即
	//     互斥:与在飞创建(单盘链或冗余链,共享装配闸)重叠任一成员的
	//     后到者 typed OPERATION_IN_PROGRESS 拒绝,杜绝「两请求消费同一
	//     笔 COMPLETE → 逐成员闸同时放行 → 聚合效应双重执行」的缺陷链;
	//     链出口释放,串行重放不误伤(见 create_gate.go)。
	release, err := c.gate.Acquire(majorMinors)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	defer release()
	// (1.5) 纳管前嵌套挂载识别(§5.2,naslo-7nt0):请求根之下已有挂载点
	//       → typed NESTED_MOUNTS,零效应零台账;挂载表读不出 = 观察不
	//       完整,同样拒绝(fail-closed)。
	if err := refuseNestedMountsUnder(c.nested, mountPoint); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// (2) 新鲜观察。
	scan, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// (3) 引用事实装载(一次;逐成员闸共用)。
	refs, err := loadDeviceReferences(ctx, c.db, c.refs, "")
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// (4) 逐成员四拒腿闸:任一命中零效应。全部放行才走到 (5)。
	for i, m := range req.Members {
		refKey, err := c.refs.ResolveDeviceRef(ctx, deviceRefs[i])
		if err != nil {
			return RedundantSpaceOutcome{}, fmt.Errorf("storage: resolve member %d ref %s: %w", i, deviceRefs[i], err)
		}
		if _, err := CheckDestructiveTargetVerdict(GateInput{
			Verb: GateFormat,
			Expected: DeviceExpectation{
				MajorMinor: m.MajorMinor, DeviceRef: deviceRefs[i],
				WWN: m.ExpectedWWN, Serial: m.ExpectedSerial,
				SizeBytes: m.ExpectedSizeBytes, Blank: true,
			},
			Scan:           scan,
			ResolvedRefKey: refKey,
			References:     refs,
			Authorization: DeviceAuthorization{
				Advanced:                 req.AdvancedStorage,
				SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
			},
		}); err != nil {
			return RedundantSpaceOutcome{}, fmt.Errorf("storage: member %d (%s): %w", i, m.MajorMinor, err)
		}
	}
	// (5) 聚合效应(逐成员闸与串行闸放行后恰好一次;失败逐字上抛,零台账行)。
	receipt, err := c.effect.CreateRedundant(ctx, RedundantEffectRequest{
		Layout: req.Layout, Members: deviceRefs,
	})
	if err != nil {
		return RedundantSpaceOutcome{}, fmt.Errorf("storage: redundant create %s: %w", req.Layout, err)
	}
	// (6) 收据核算:效应必须自证身份并逐成员读回(少一个 = 结果不明)。
	if err := auditRedundantReceipt(req.Layout, backend, deviceRefs, receipt); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// (7) 上层文件系统腿:块设备后端(mdadm/LVM)在聚合设备上格式化
	// (既有端口,收据自带 FS 身份);btrfs 的 mkfs 就是格式化——挂载
	// 表里的类型词是 btrfs,身份是收据里的 FS UUID。
	fsType, fsIdentity := req.FSType, receipt.BackendIdentity
	if backend == BackendBtrfs {
		fsType = BackendBtrfs
	}
	if blockBackend {
		// 聚合设备不是扫描台账里的盘,major:minor/serial 证据缺席——
		// 上层格式化的证据形状由效应实现裁决(单盘链的 helper 适配拒绝
		// 无证据请求;聚合设备的动作族随冗余后端落地,naslo-1pq 范围外)。
		fsReceipt, err := c.format.FormatDevice(ctx, FormatRequest{
			DeviceRef: receipt.DeviceRef,
			FSType:    req.FSType,
		})
		if err != nil {
			return RedundantSpaceOutcome{}, fmt.Errorf("storage: format assembled device %s: %w", receipt.DeviceRef, err)
		}
		if fsReceipt.FSUUID == "" {
			return RedundantSpaceOutcome{}, errs.E(errs.CodeInternal,
				"format effect did not report the new filesystem identity on the assembled device; refusing to settle an unobserved receipt",
				"deviceRef", receipt.DeviceRef)
		}
		fsType, fsIdentity = fsReceipt.FSType, fsReceipt.FSUUID
	}
	// (8) 写后必观察:效应(聚合/btrfs mkfs/上层格式化)已改变世界——先经
	//     ScanInvalidator 宣告既有观察全部退休(naslo-w10 缝;naslo-0vl 随
	//     冗余链同批接上,ScanInvalidator 端口注释同文),再取新鲜观察。
	//     水位线同时是域级兜底钉:拿到的观察若采集不晚于水位线(观察面
	//     实现不诚实,或配额内合并了效应进行中的扫描),一律 typed 拒;
	//     效应后同成员二次 create 的空盘闸因此只能拿到效应后的观察,
	//     绝不二次聚合/格式化。
	watermark := c.stale.ForceRefresh()
	if err := c.verifyPostObservation(ctx, watermark, backend, req, receipt, fsIdentity, fsType); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// (9) 空间、storage.create 审计、绑定与 PENDING 挂载意图同一事务落账。
	//     多成员空间的硬件强字段留空——身份锚是后端对象身份，不是单盘。
	//     宿主挂载/fstab 效应留在 SettleMount；失败或结果不明时完整台账
	//     与 PENDING 意图仍可通过 SettleMount 明确恢复。
	space, binding, record, err := CreateManagedSpaceWithMountIntent(ctx, c.db,
		SpaceSpec{Name: req.Name}, SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"chain":    "redundant",
				"backend":  receipt.Backend,
				"layout":   receipt.Layout,
				"identity": receipt.BackendIdentity,
				"members":  strings.Join(receipt.Members, ","),
				"fs_type":  fsType,
				"fs_uuid":  fsIdentity,
			},
		}, BindingSpec{
			Provider: backend,
			FsUUID:   fsIdentity,
			Path:     mountPoint,
		}, RecordMountSpec{
			Device:     receipt.DeviceRef,
			MountPoint: mountPoint,
			FSType:     fsType,
			Options:    req.MountOptions,
		})
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// coMountedRefs:聚合成员集随挂载结算交予探针——多设备文件系统
	// (btrfs)的挂载行是匿名设备号,by-uuid 引用按 udev 事件序指向任意
	// 成员,单成员 rdev 匹配带竞态(naslo-tr4p run 7/11 逐字对照);挂载
	// 行的超块段源成员按「记录设备 ∪ 成员集」判定。
	settled, backupPath, err := SettleMount(ctx, c.db, record.UID, c.mount, deviceRefs...)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	final, err := GetSpace(ctx, c.db, space.UID)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	return RedundantSpaceOutcome{Space: final, Binding: binding, Mount: settled,
		FstabBackupPath: backupPath, Receipt: receipt}, nil
}

// validateRedundantRequest 做效应之前的词形裁决:名称(产品词形,
// naslo-fe1p 与 SpaceSpec.validate 同规)、布局词、后端派生。
func validateRedundantRequest(req CreateRedundantSpaceRequest) (string, error) {
	if !validSpaceName(strings.TrimSpace(req.Name)) {
		return "", spaceNameSchemaError(req.Name)
	}
	backend, ok := LayoutBackend(req.Layout)
	if !ok {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("redundant layout %q is not in the product vocabulary", req.Layout),
			"field", "layout", "layout", req.Layout)
	}
	if backend == BackendBtrfs && req.FSType != "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"btrfs layouts format with mkfs.btrfs itself: fsType must be empty",
			"field", "fsType", "fsType", req.FSType)
	}
	if backend == BackendZFS {
		// ZFS 词形级拒绝(不静默忽略):池就是原生结构,无上层格式化;
		// 数据集模板选项是产品词形(canmount=noauto+受控挂载点+旋钮,
		// Provider argv 白名单钉死),不开放客户端自定义;zfs 消费盘,
		// 不消费目录分支。
		if req.FSType != "" {
			return "", errs.E(errs.CodeSchemaInvalid,
				"zfs layouts are the native structure themselves: fsType must be empty (no upper-layer format)",
				"field", "fsType", "fsType", req.FSType)
		}
		if strings.TrimSpace(req.MountOptions) != "" {
			return "", errs.E(errs.CodeSchemaInvalid,
				"zfs dataset properties are the product pinned template (canmount=noauto + controlled mountpoint): client-supplied options are not offered",
				"field", "options", "options", req.MountOptions)
		}
		if len(req.Branches) != 0 {
			return "", errs.E(errs.CodeSchemaInvalid,
				"zfs pools consume blank member disks, not directory branches: submit members",
				"field", "branches", "branches", fmt.Sprintf("%d", len(req.Branches)))
		}
	}
	if backend == BackendMergerfs {
		if req.FSType != "" {
			return "", errs.E(errs.CodeSchemaInvalid,
				"mergerfs aggregation formats nothing: fsType must be empty",
				"field", "fsType", "fsType", req.FSType)
		}
		if strings.TrimSpace(req.MountOptions) != "" {
			return "", errs.E(errs.CodeSchemaInvalid,
				"mergerfs mount options are the product pinned word form (allow_other,default_permissions plus the minted fsname): client-supplied options are not offered",
				"field", "options", "options", req.MountOptions)
		}
		if len(req.Members) != 0 {
			// mergerfs 的成员是既有目录不是盘:members 词形只服务块设备
			// 后端,提交即词形违反——静默忽略会把空盘身份钉扎词形伪装成
			// 被接受(词形级拒绝,不静默忽略)。
			return "", errs.E(errs.CodeSchemaInvalid,
				"mergerfs aggregates existing directory trees, not disks: member disk identities are not part of this layout (submit branches)",
				"field", "members", "members", fmt.Sprintf("%d", len(req.Members)))
		}
		if len(req.Branches) == 0 {
			return "", errs.E(errs.CodeSchemaInvalid,
				"mergerfs aggregation requires branch directories in branches", "field", "branches")
		}
	}
	return backend, nil
}

// MergerfsFSType 是 mergerfs 聚合挂载的内核类型词(mountinfo/fstab 同词;
// 2026-10-06 实机钉死,fstab 封闭词表在册)。域侧独立常量:跨包不互
// import,providers/mergerfs.FSType 是同源词的 Provider 侧拼写。
const MergerfsFSType = "fuse.mergerfs"

// mergerfs fstab 选项的产品词形(顺序即 fstab 语义的一部分;与挂载效应
// argv 的 -o 词同序,经 fstab 封闭词表与 VM 实机 fstab 装载验证)。
func mergerfsFstabOptions(fsname string) string {
	return "allow_other,default_permissions,fsname=" + fsname
}

// normalizeMergerfsBranches 钉分支词形(域侧保守词形,与
// providers/mergerfs validBranchPath 同形独立实现——跨包不互 import 是
// 仓内既有纪律):TrimSpace、绝对路径、字符集 [A-Za-z0-9/_ .-](冒号是
// 分支表分隔符,glob 转义未实测不入词表)、Clean 后逐字相等(穿越与
// 归一路径形态拒绝)、查重(同目录聚合两次是词形级确定性违反)。
func normalizeMergerfsBranches(raw []string) ([]string, error) {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for i, b := range raw {
		b = strings.TrimSpace(b)
		if b == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("branch %d must not be empty", i), "field", "branches", "index", fmt.Sprintf("%d", i))
		}
		if !filepath.IsAbs(b) {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("branch %d %q must be an absolute directory path", i, b),
				"field", "branches", "index", fmt.Sprintf("%d", i), "branch", b)
		}
		clean := filepath.Clean(b)
		if clean != b || clean == "/" || strings.HasPrefix(clean, "/../") {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("branch %d %q is not in the normalized word form", i, b),
				"field", "branches", "index", fmt.Sprintf("%d", i), "branch", b)
		}
		for j := 0; j < len(clean); j++ {
			c := clean[j]
			switch {
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			case c == '/' || c == '_' || c == '-' || c == '.':
			default:
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("branch %d %q carries a character outside the branch word form (colon is the branch-table separator; whitespace is hostile in the fstab/mountinfo ecosystem)", i, clean),
					"field", "branches", "index", fmt.Sprintf("%d", i), "branch", clean)
			}
		}
		if seen[clean] {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("branch %d %q repeats in the branch table: a directory cannot enter an aggregate twice", i, clean),
				"field", "branches", "index", fmt.Sprintf("%d", i), "branch", clean)
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out, nil
}

// mergerfsBranchKeys 是分支链的串行闸键:分支路径本身(分支不是盘,
// major:minor 键无意义;路径键给出 mergerfs-vs-mergerfs 的互斥——同一
// 分支集合上的并发聚合后到者 typed OPERATION_IN_PROGRESS)。
func mergerfsBranchKeys(branches []string) []string {
	keys := make([]string, 0, len(branches))
	for _, b := range branches {
		keys = append(keys, "branch:"+b)
	}
	return keys
}

// createMergerfs 是 mergerfs 聚合创建链(naslo-bene)。与块设备链同一
// 法系、不同的成员语义:分支是既有目录,不是盘——
//
//	请求词形 → 分支串行闸 → 分支写前观察(已存在目录)→
//	聚合挂载效应(helper 特权通道,恰好一次)→ 收据核算 →
//	扫描台账退休 → 空间+绑定+PENDING 挂载意图 → fstab 结算。
//
// 身份:域铸造 fsname(mfs-+16 hex,provider 词形闸复核)——聚合没有
// 内在身份,挂载 -o fsname= 让挂载表 source 与 fstab 选项携带同一词,
// nasd 非 root 进程读 /proc/self/mountinfo 即可证明身份(绑定强字段
// fs_uuid 携带它;审计 details 记 identity_kind)。三态与零写纪律同
// 块设备链:效应失败/收据不认账 → 零台账行;结算失败 → 完整台账 +
// PENDING 意图留给显式 SettleMount 重试。
func (c *RedundantSpaceCreator) createMergerfs(ctx context.Context, req CreateRedundantSpaceRequest, mountPoint string) (RedundantSpaceOutcome, error) {
	branches, err := normalizeMergerfsBranches(req.Branches)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 布局词表闸以分支数计成员数(LayoutMergerfsAgg 最小 2,域表冻结;
	// 2026-10-16 VM 竖切钉死形态为双分支)。
	if err := ValidateRedundantLayout(req.Layout, BackendMergerfs, len(branches)); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 串行闸:分支键集(见 mergerfsBranchKeys)。
	release, err := c.gate.Acquire(mergerfsBranchKeys(branches))
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	defer release()
	// 纳管前嵌套挂载识别(§5.2,naslo-7nt0):请求根之下已有挂载点 →
	// typed NESTED_MOUNTS,零效应零台账;挂载表读不出 = 观察不完整,
	// 同样拒绝(fail-closed)。
	if err := refuseNestedMountsUnder(c.nested, mountPoint); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 写前观察:分支必须是此刻已存在的目录(§5.1「后端先聚合文件树」;
	// 观察缝与结算探针同一 StatTarget 注入面,生产 = os.Stat)。观察不
	// 出/缺席/不是目录都是 typed 拒绝,零效应——mergerfs 对缺分支的真实
	// 回答(建目录还是拒绝)不冒充为已钉死语义。
	stat := c.mount.StatTarget
	if stat == nil {
		stat = os.Stat
	}
	for i, b := range branches {
		fi, err := stat(b)
		if err != nil {
			return RedundantSpaceOutcome{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("branch %d %s cannot be observed: %v", i, b, err),
				"reason", ReasonMergerfsBranchUnobservable, "branch", b)
		}
		if !fi.IsDir() {
			return RedundantSpaceOutcome{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("branch %d %s is not a directory: mergerfs aggregates existing directory trees, not files or devices", i, b),
				"reason", ReasonMergerfsBranchNotDirectory, "branch", b)
		}
	}
	// 聚合身份铸造:fsname 词形见 mergerfs.FSNameWordForm(域侧独立钉;
	// 收据、挂载 argv、fstab 选项三处同词)。
	fsname := "mfs-" + ids.NewHex(8)
	// 聚合效应(挂载+双重读回收据;失败逐字上抛,零台账行——效应可能已
	// 落地的 UNCERTAIN 也原样上抛,重试经完整创建流显式重发,纪律 4/6)。
	receipt, err := c.effect.CreateRedundant(ctx, RedundantEffectRequest{
		Layout:     req.Layout,
		Members:    branches,
		MountPoint: mountPoint,
		FSName:     fsname,
	})
	if err != nil {
		return RedundantSpaceOutcome{}, fmt.Errorf("storage: mergerfs aggregate create %s: %w", req.Layout, err)
	}
	// 收据核算(与块设备链同一核算面:身份自证 + 分支读回覆盖请求全集;
	// DeviceRef = 分支表词形,绑定的访问位置语义由 Path 承载)。
	if err := auditRedundantReceipt(req.Layout, BackendMergerfs, branches, receipt); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 世界已变:mountinfo 是设备扫描的两主源之一,挂载效应落地即宣告
	// 既有观察退休(naslo-26k 缝;下一次 EnsureFresh 必是效应后重观察)。
	c.stale.ForceRefresh()
	// 空间、storage.create 审计、绑定与 PENDING 挂载意图同一事务落账。
	// 绑定强字段 fs_uuid 携带 fsname(聚合的后端身份;字段名是模式词汇,
	// 身份语义由 identity_kind 审计细节承载)。
	space, binding, record, err := CreateManagedSpaceWithMountIntent(ctx, c.db,
		SpaceSpec{Name: req.Name}, SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"chain":         "redundant",
				"backend":       receipt.Backend,
				"layout":        receipt.Layout,
				"identity":      receipt.BackendIdentity,
				"identity_kind": "mergerfs.fsname",
				"members":       receipt.DeviceRef,
				"fs_type":       MergerfsFSType,
				"fs_uuid":       receipt.BackendIdentity,
			},
		}, BindingSpec{
			Provider: BackendMergerfs,
			FsUUID:   receipt.BackendIdentity,
			Path:     mountPoint,
		}, RecordMountSpec{
			Device:     receipt.DeviceRef,
			MountPoint: mountPoint,
			FSType:     MergerfsFSType,
			Options:    mergerfsFstabOptions(fsname),
		})
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// fstab 结算:挂载已由效应腿落在场,结算探针(fuse.mergerfs 腿,
	// mountpoint+source 双核)直接取得证据 → fstab.add → CAS APPLIED。
	// 失败或结果不明时完整台账与 PENDING 意图仍可通过 SettleMount 明确
	// 恢复(挂载在场 → 重试直达 fstab.add)。
	settled, backupPath, err := SettleMount(ctx, c.db, record.UID, c.mount)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	final, err := GetSpace(ctx, c.db, space.UID)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	return RedundantSpaceOutcome{Space: final, Binding: binding, Mount: settled,
		FstabBackupPath: backupPath, Receipt: receipt}, nil
}

// normalizeRedundantMemberIdentities 是成员盘身份钉扎的词形段(块设备
// 链与 zfs 池链共用;mergerfs 的成员是分支不进本面):设备引用归一、
// major:minor 词形、查重(naslo-h4uv:重复 major:minor 是确定性约束
// 违反——重复行能凑满布局最小成员数,拒绝词不得退化成后端 stderr
// 伪因)。返回按请求序的设备引用与内核身份双列。
func normalizeRedundantMemberIdentities(members []RedundantMemberSpec) ([]string, []string, error) {
	deviceRefs := make([]string, 0, len(members))
	majorMinors := make([]string, 0, len(members))
	seenMembers := make(map[string]int, len(members))
	for i, m := range members {
		ref, err := normalizeDeviceRef(m.DeviceRef)
		if err != nil {
			return nil, nil, fmt.Errorf("storage: member %d device ref: %w", i, err)
		}
		if !validDeviceString(m.MajorMinor) {
			return nil, nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("member %d must carry a major:minor kernel identity", i),
				"field", "members", "index", fmt.Sprintf("%d", i), "majorMinor", m.MajorMinor)
		}
		if first, dup := seenMembers[m.MajorMinor]; dup {
			return nil, nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("member %d repeats device %s (first listed as member %d): a device cannot enter an aggregate twice and a duplicate row only inflates the member count past the layout minimum", i, m.MajorMinor, first),
				"field", "members", "index", fmt.Sprintf("%d", i), "majorMinor", m.MajorMinor)
		}
		seenMembers[m.MajorMinor] = i
		deviceRefs = append(deviceRefs, ref)
		majorMinors = append(majorMinors, m.MajorMinor)
	}
	return deviceRefs, majorMinors, nil
}

// zfsDatasetLeaf 是池内数据集的产品词:一个池一个受管数据集(canmount=
// noauto 模板承载空间挂载;池根 canmount=off/mountpoint=none 永不挂载)。
// 池名铸造词形是 "nsl-"+16 hex(与 providers/zfs validZFSName 的词形域
// 同源独立拼写——跨包不互 import;小写十六进制无空白/选项形,zfs 名字
// 词形天然通过),词形钉测在 create_redundant_zfs_test.go。
const zfsDatasetLeaf = "data"

// createZFS 是 ZFS 池创建链(naslo-bene 放行)。与块设备链同一法系、
// 不同的后端语义:
//
//	请求词形 → 挂载点钉根 → 成员词形/查重 → 串行闸(major:minor 键)→
//	嵌套挂载识别 → 新鲜观察 → 逐成员四拒腿闸(GateFormat/Blank——
//	zfs 消费盘)→ 池+数据集效应(恰好一次,产品铸造池名)→
//	收据核算(池 GUID 自证 + 成员读回覆盖请求全集)→ 扫描台账退休 →
//	写后必观察(每成员闭包携带 zfs_member 签名)→
//	空间+绑定+PENDING zfs 意图(同一事务)→ 数据集显式挂载结算。
//
// 身份:绑定强字段 fs_uuid 携带池 GUID(mergerfs fsname 先例:字段名
// 是模式词汇,身份语义由 identity_kind=zfs.pool_guid 审计细节承载);
// 挂载意图走 storage_zfs_pool_records(zfs 在 fstab 词表外且盲挂禁止
// 落盘,fstab 链对它恒拒——挂载持久化不是 fstab 影子)。三态与零写
// 纪律同块设备链:效应失败/收据不认账/写后观察不认账 → 零台账行;
// 结算失败 → 完整台账 + PENDING 意图留给显式 SettleZFSDatasetMount
// 重试。
func (c *RedundantSpaceCreator) createZFS(ctx context.Context, req CreateRedundantSpaceRequest, mountPoint string) (RedundantSpaceOutcome, error) {
	if len(req.Members) == 0 {
		return RedundantSpaceOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"zfs pool creation requires member disks", "field", "members")
	}
	if err := ValidateRedundantLayout(req.Layout, BackendZFS, len(req.Members)); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	deviceRefs, majorMinors, err := normalizeRedundantMemberIdentities(req.Members)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 串行闸:成员设备键(与块设备链同一张闸——zfs 成员是盘,跨链重叠
	// 设备集互斥同规,naslo-dvd6)。
	release, err := c.gate.Acquire(majorMinors)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	defer release()
	// 纳管前嵌套挂载识别(§5.2,naslo-7nt0):请求根之下已有挂载点 →
	// typed NESTED_MOUNTS,零效应零台账;挂载表读不出 = 观察不完整,
	// 同样拒绝(fail-closed)。
	if err := refuseNestedMountsUnder(c.nested, mountPoint); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 新鲜观察 + 引用事实装载 + 逐成员四拒腿闸(与块设备链逐字同形)。
	scan, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	refs, err := loadDeviceReferences(ctx, c.db, c.refs, "")
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	for i, m := range req.Members {
		refKey, err := c.refs.ResolveDeviceRef(ctx, deviceRefs[i])
		if err != nil {
			return RedundantSpaceOutcome{}, fmt.Errorf("storage: resolve member %d ref %s: %w", i, deviceRefs[i], err)
		}
		if _, err := CheckDestructiveTargetVerdict(GateInput{
			Verb: GateFormat,
			Expected: DeviceExpectation{
				MajorMinor: m.MajorMinor, DeviceRef: deviceRefs[i],
				WWN: m.ExpectedWWN, Serial: m.ExpectedSerial,
				SizeBytes: m.ExpectedSizeBytes, Blank: true,
			},
			Scan:           scan,
			ResolvedRefKey: refKey,
			References:     refs,
			Authorization: DeviceAuthorization{
				Advanced:                 req.AdvancedStorage,
				SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
			},
		}); err != nil {
			return RedundantSpaceOutcome{}, fmt.Errorf("storage: member %d (%s): %w", i, m.MajorMinor, err)
		}
	}
	// 池名铸造:产品词形(nsl-+16 hex;名字是寻址词不是身份——名字同
	// ≠身份同,池 GUID 才是身份,Provider 面 doc.go 同文)。数据集词
	// <pool>/data 由效应落模板(canmount=noauto+受控挂载点)。
	poolName := "nsl-" + ids.NewHex(8)
	dataset := poolName + "/" + zfsDatasetLeaf
	// 池+数据集效应(恰好一次;失败逐字上抛,零台账行——效应可能已落
	// 地的 UNCERTAIN 也原样上抛,重试经完整创建流显式重发,纪律 4/6)。
	receipt, err := c.effect.CreateRedundant(ctx, RedundantEffectRequest{
		Layout: req.Layout, Members: deviceRefs,
		MountPoint: mountPoint, PoolName: poolName,
	})
	if err != nil {
		return RedundantSpaceOutcome{}, fmt.Errorf("storage: zfs pool create %s: %w", req.Layout, err)
	}
	// 收据核算(与块设备链同一核算面:池 GUID 自证 + 成员读回覆盖请求
	// 全集;DeviceRef = 数据集名,挂载动词的寻址词)。
	if err := auditRedundantReceipt(req.Layout, BackendZFS, deviceRefs, receipt); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 收据自洽:数据集必须坐在自己铸造的池上(效应答了别的池 = 名字
	// 背后换了世界,拒绝落账)。
	if receipt.DeviceRef != dataset {
		return RedundantSpaceOutcome{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("zfs receipt reports dataset %q, not the minted %q; refusing to settle a foreign pool", receipt.DeviceRef, dataset),
			"want", dataset, "got", receipt.DeviceRef, "pool", poolName)
	}
	// 世界已变:建池改写成员盘分区表与签名——既有观察全部退休,写后
	// 必观察必是效应后的重观察(naslo-0vl/w10 同规)。
	watermark := c.stale.ForceRefresh()
	if err := c.verifyZFSPostObservation(ctx, watermark, req); err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 空间、storage.create 审计、绑定(Provider=zfs,FsUUID=池 GUID)与
	// PENDING zfs 挂载意图同一事务落账(zfspool.go)。
	space, binding, record, err := CreateManagedSpaceWithZFSIntent(ctx, c.db,
		SpaceSpec{Name: req.Name}, SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"chain":         "redundant",
				"backend":       receipt.Backend,
				"layout":        receipt.Layout,
				"identity":      receipt.BackendIdentity,
				"identity_kind": "zfs.pool_guid",
				"members":       strings.Join(receipt.Members, ","),
				"pool":          poolName,
				"dataset":       receipt.DeviceRef,
				"fs_type":       ZFSMountFSType,
				"fs_uuid":       receipt.BackendIdentity,
			},
		}, BindingSpec{
			Provider: BackendZFS,
			FsUUID:   receipt.BackendIdentity,
			Path:     mountPoint,
		}, ZFSRecordSpec{
			PoolName:   poolName,
			PoolGUID:   receipt.BackendIdentity,
			Dataset:    receipt.DeviceRef,
			MountPoint: mountPoint,
		})
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	// 数据集显式挂载结算:canmount=noauto 的挂载是 Provider 原生动词,
	// 挂载表 fstype=zfs 观察认账 → CAS MOUNTED。失败或结果不明时完整
	// 台账与 PENDING 意图仍可通过 SettleZFSDatasetMount 明确恢复。
	settled, err := SettleZFSDatasetMount(ctx, c.db, record.UID, c.mount)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	final, err := GetSpace(ctx, c.db, space.UID)
	if err != nil {
		return RedundantSpaceOutcome{}, err
	}
	return RedundantSpaceOutcome{Space: final, Binding: binding,
		Receipt: receipt, ZFS: &settled}, nil
}

// verifyZFSPostObservation 是 zfs 池腿的写后必观察:效应后观察必须确认
// 每个请求成员的闭包携带 zfs_member 签名(zfs 标签坐在成员盘的 -part1
// 分区上,扫描判定面对该词的事实面提升见 devicecandidate.go;旧仓台账
// §43.3-1 证据),且必须采集于效应退休水位线之后(watermark 零值 = 未
// 宣告,兜底钉不启用,块设备链同款语义)。身份确认轴是收据里的池 GUID
// 读回(Provider 效应面);这里不比对 lsblk 的成员 UUID 与十进制 GUID
// 的词形等价——该逐字样本不在案,不做无证据比对(纪律 9),签名在场
// 即成员盘被效应触及的诚实证据。
func (c *RedundantSpaceCreator) verifyZFSPostObservation(ctx context.Context, watermark time.Time,
	req CreateRedundantSpaceRequest) error {
	scan2, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-create observation was not collected after the zfs pool effect (waterline %s); the pre-effect world cannot confirm pool members",
			watermark.Format(time.RFC3339))
	}
	verify := func(s *CommittedScan) error {
		for i, m := range req.Members {
			device, _, found := findJudgedDevice(s, m.MajorMinor)
			if !found {
				return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
					"post-create observation does not carry member %d (%s); refusing to settle an uncertain effect", i, m.MajorMinor)
			}
			if !closureCarriesZFSSignature(s, device) {
				return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
					"post-create observation does not confirm the zfs member signature on member %d (%s); refusing to settle an uncertain effect", i, m.MajorMinor)
			}
		}
		return nil
	}
	if err := verify(scan2); err == nil {
		return nil
	}
	// 窗口耗尽:以最后一笔观察产出与原先逐字相同的 typed 拒(分区表
	// 传播窗的有界重试,效应从不重试——confirmPostEffectScan 同款)。
	scan2, _, err = confirmPostEffectScan(ctx, c.scans, c.stale, scan2,
		func(s *CommittedScan) bool { return verify(s) == nil })
	if err != nil {
		return err
	}
	return verify(scan2)
}

// closureCarriesZFSSignature 报告成员盘闭包(自身+分区/后代)内是否观
// 察到 zfs_member 签名(标签在分区上,整盘节点自身可能只有分区表——
// 与 devicecandidate.go 的 IN_USE 规则同一消费事实)。
func closureCarriesZFSSignature(s *CommittedScan, device ObservedDevice) bool {
	keys := deviceClosureKeys(s, device)
	for _, row := range scanDeviceRows(s) {
		if containsString(keys, row.MajorMinor) && row.Fstype == ZFSMemberFSType {
			return true
		}
	}
	return false
}

// auditRedundantReceipt 核算收据:身份自证 + 成员全覆盖(成员盘身份钉扎
// 的效应侧半:收据少报任何一个请求成员 = 效应结果不可信,typed INTERNAL
// 拒绝落账——效应可能已发生,盘的实际状态留给下一次闸判定)。
func auditRedundantReceipt(layout, backend string, requested []string, r RedundantCreateReceipt) error {
	if r.Backend != backend || r.Layout != layout {
		return errs.E(errs.CodeInternal,
			"redundant receipt does not answer the requested backend/layout; refusing to settle a mismatched receipt",
			"want", backend+"/"+layout, "got", r.Backend+"/"+r.Layout)
	}
	if r.BackendIdentity == "" {
		return errs.E(errs.CodeInternal,
			"redundant effect did not report the new backend identity; refusing to settle an unobserved receipt",
			"backend", backend)
	}
	if r.DeviceRef == "" {
		return errs.E(errs.CodeInternal,
			"redundant effect did not report the assembled device reference",
			"backend", backend)
	}
	seen := map[string]bool{}
	for _, m := range r.Members {
		seen[m] = true
	}
	for _, ref := range requested {
		if !seen[ref] {
			return errs.E(errs.CodeInternal,
				"redundant receipt does not account for every requested member; refusing to settle a partial aggregate",
				"backend", backend, "missing", ref)
		}
	}
	return nil
}

// verifyPostObservation 是写后必观察腿:最新观察必须确认新后端身份,且
// 必须采集于效应退休水位线之后(watermark 零值 = 未宣告,兜底钉不启用;
// naslo-w10 同款语义)。任何不成立都是 OBSERVATION_STALE——结果不明,
// 绝不结算成已创建,绝不重试第二效应。
//   - btrfs:每个请求成员都以 fstype=btrfs + FS UUID 出现(2026-10-06 宿主
//     实测的多设备 lsblk 形态);
//   - mdadm/LVM:聚合设备引用解析到内核身份,其上以 fstype=FS 类型 +
//     FS UUID 出现(与单盘同一裁决;md/dm 节点在 lsblk 冻结向量里按实测
//     出现,身份列依赖 udev——容器无 udev 时身份列为空,如实 STALE,
//     VM 腿在真实宿主上闭环)。
//
// 刚诞生的聚合身份同样要经 udev 传播窗才对 lsblk 可解析(naslo-26k 同批
// 缝):第一笔不认账时在有界窗口内重观察(每笔都是真实的 settle+重读,
// confirmPostEffectScan),窗口耗尽仍不认账才按结果不明拒绝——绝不重试
// 第二效应(纪律 4/6)。
func (c *RedundantSpaceCreator) verifyPostObservation(ctx context.Context, watermark time.Time,
	backend string, req CreateRedundantSpaceRequest, receipt RedundantCreateReceipt, fsIdentity, fsType string) error {
	scan2, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-create observation was not collected after the redundant effect (waterline %s); the pre-effect world cannot confirm backend %q on %s",
			watermark.Format(time.RFC3339), backend, req.Layout)
	}
	// verify 对一笔观察产出确认(nil)或与原先逐字相同的 typed 拒;窗口
	// 谓词取它的 nil 性。
	verify := func(s *CommittedScan) error {
		if backend == BackendBtrfs {
			for i, m := range req.Members {
				device, _, found := findJudgedDevice(s, m.MajorMinor)
				if !found || device.Fstype != BackendBtrfs || device.UUID != fsIdentity {
					return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
						"post-create observation does not confirm btrfs fs %s on member %d (%s); refusing to settle an uncertain effect",
						fsIdentity, i, m.MajorMinor)
				}
			}
			return nil
		}
		key, err := c.refs.ResolveDeviceRef(ctx, receipt.DeviceRef)
		if err != nil {
			return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"assembled device reference %s is not observable after creation: %v", receipt.DeviceRef, err)
		}
		device, _, found := findJudgedDevice(s, key)
		if !found || device.UUID != fsIdentity || device.Fstype != fsType {
			return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"post-create observation does not confirm fs %q on assembled device %s; refusing to settle an uncertain effect",
				fsIdentity, receipt.DeviceRef)
		}
		return nil
	}
	if err := verify(scan2); err == nil {
		return nil
	}
	// 窗口耗尽:以最后一笔观察产出与原先逐字相同的 typed 拒(verified
	// 恒非 nil——窗口只在有不认账观察时才打开)。
	scan2, _, err = confirmPostEffectScan(ctx, c.scans, c.stale, scan2,
		func(s *CommittedScan) bool { return verify(s) == nil })
	if err != nil {
		return err
	}
	return verify(scan2)
}
